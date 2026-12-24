package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

type telegramBotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

var telegramBotCommands = []telegramBotCommand{
	{Command: "menu", Description: "快捷菜单"},
	{Command: "status", Description: "查看系统状态"},
	{Command: "subs", Description: "远程订阅列表"},
	{Command: "nodes", Description: "手动节点列表"},
	{Command: "list", Description: "分类列表选择"},
	{Command: "profiles", Description: "订阅组列表"},
	{Command: "sub", Description: "获取订阅链接"},
	{Command: "bind", Description: "绑定默认订阅组"},
	{Command: "unbind", Description: "解绑默认订阅组"},
	{Command: "info", Description: "查看节点详情"},
	{Command: "tags", Description: "标签管理"},
	{Command: "search", Description: "搜索节点或订阅"},
	{Command: "import", Description: "导入订阅或节点"},
	{Command: "export", Description: "导出手动节点"},
	{Command: "sort", Description: "排序手动节点"},
	{Command: "dup", Description: "检测或清理重复节点"},
	{Command: "refresh", Description: "刷新订阅缓存"},
	{Command: "backup", Description: "触发云端备份"},
	{Command: "rotate", Description: "轮换订阅 Token"},
	{Command: "workers", Description: "查看代理主机状态"},
	{Command: "certs", Description: "查看 TLS 证书有效期"},
	{Command: "restart", Description: "重启主机代理内核"},
	{Command: "id", Description: "查看当前用户与聊天 ID"},
	{Command: "help", Description: "帮助说明"},
}

// AnyIDToString normalizes string or numeric Telegram chat/user IDs into a trimmed string.
func AnyIDToString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return fmt.Sprintf("%.0f", x)
	case int64:
		return fmt.Sprintf("%d", x)
	case int:
		return fmt.Sprintf("%d", x)
	case json.Number:
		return strings.TrimSpace(x.String())
	default:
		return ""
	}
}

// CoreStatus summarizes installation and runtime state for one proxy core.
type CoreStatus struct {
	Installed bool
	Running   bool
}

// WorkerSummary describes an Agent Worker host for Telegram operational commands.
type WorkerSummary struct {
	ID         string
	Name       string
	Region     string
	PublicHost string
	Online     bool
	Cores      map[string]CoreStatus
	LastError  string
}

// CertSummary describes a Master-managed or Worker-local certificate for /certs.
type CertSummary struct {
	Domain     string
	Source     string // "master" | "worker"
	WorkerName string
	DaysLeft   int
	Method     string
}

// AgentOps exposes Agent Hub host/cert inspection and remote restart operations to the Telegram service.
type AgentOps interface {
	ListWorkerSummaries() []WorkerSummary
	ListCertSummaries() []CertSummary
	DispatchRestartCommand(workerQuery, core string) (workerName, action string, err error)
}

// BackupOps exposes remote backup operations to Telegram bot commands.
type BackupOps interface {
	RunWebdavBackupDefault(ctx context.Context, trigger string) (map[string]any, error)
	RunR2BackupDefault(ctx context.Context, trigger string) (map[string]any, error)
}

// SubscriptionSyncOps exposes scheduled subscription refresh to Telegram bot commands.
type SubscriptionSyncOps interface {
	RunSubscriptionsSilent(ctx context.Context, force bool) (map[string]any, error)
}

// Deps supplies repository, scheduler, backup, and callback dependencies to the Telegram service.
type Deps struct {
	Settings                *repo.SettingsRepo
	Data                    *repo.DataRepo
	Cache                   *repo.CacheRepo
	Backup                  BackupOps
	Cron                    SubscriptionSyncOps
	Agent                   AgentOps
	Notifier                *NotificationDispatcher
	PublicURL               string
	Logger                  *log.Logger
	LogManager              *logging.Manager
	OutboundPolicy          netutil.OutboundPolicy
	TestBaseURL             string
	RotateSubscriptionToken func(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int)
}

const (
	defaultTelegramWebhookWorkers = 16
	maxSeenTelegramUpdates        = 512
	seenTelegramUpdateTTL         = 10 * time.Minute
	telegramWebhookTimeout        = 60 * time.Second
)

// Service orchestrates interactive Telegram Bot commands and delegates outbound delivery to NotificationDispatcher.
type Service struct {
	settings                *repo.SettingsRepo
	notifier                *NotificationDispatcher
	data                    *repo.DataRepo
	cache                   *repo.CacheRepo
	backup                  BackupOps
	cron                    SubscriptionSyncOps
	agent                   AgentOps
	publicURL               string
	logger                  *log.Logger
	logMgr                  *logging.Manager
	rotateSubscriptionToken func(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int)

	webhookSem      chan struct{}
	webhookWG       sync.WaitGroup
	webhookMu       sync.Mutex
	webhookClosed   bool
	seenUpdates     map[int64]time.Time
	seenUpdateOrder []int64
}

// NewService constructs a Telegram bot service.
func NewService(deps Deps) *Service {
	notifier := deps.Notifier
	if notifier == nil {
		notifier = NewNotificationDispatcher(deps.Settings, deps.OutboundPolicy, deps.TestBaseURL)
	}
	return &Service{
		settings:                deps.Settings,
		notifier:                notifier,
		data:                    deps.Data,
		cache:                   deps.Cache,
		backup:                  deps.Backup,
		cron:                    deps.Cron,
		agent:                   deps.Agent,
		publicURL:               deps.PublicURL,
		logger:                  deps.Logger,
		logMgr:                  deps.LogManager,
		rotateSubscriptionToken: deps.RotateSubscriptionToken,
		webhookSem:              make(chan struct{}, defaultTelegramWebhookWorkers),
		seenUpdates:             make(map[int64]time.Time),
	}
}

func (s *Service) markWebhookUpdateSeen(updateID int64, now time.Time) bool {
	if s == nil || updateID <= 0 {
		return false
	}
	s.webhookMu.Lock()
	defer s.webhookMu.Unlock()
	if s.seenUpdates == nil {
		s.seenUpdates = make(map[int64]time.Time)
	}
	if exp, ok := s.seenUpdates[updateID]; ok && now.Before(exp) {
		return true
	}
	// Prune expired entries from head of ring order.
	for len(s.seenUpdateOrder) > 0 {
		head := s.seenUpdateOrder[0]
		if exp, ok := s.seenUpdates[head]; !ok || !now.Before(exp) || len(s.seenUpdateOrder) >= maxSeenTelegramUpdates {
			if ok && !now.Before(exp) {
				delete(s.seenUpdates, head)
			} else if len(s.seenUpdateOrder) >= maxSeenTelegramUpdates {
				delete(s.seenUpdates, head)
			}
			s.seenUpdateOrder = s.seenUpdateOrder[1:]
			continue
		}
		break
	}
	s.seenUpdates[updateID] = now.Add(seenTelegramUpdateTTL)
	s.seenUpdateOrder = append(s.seenUpdateOrder, updateID)
	return false
}

// WaitWebhookTasks blocks until all currently queued asynchronous webhook tasks finish or ctx expires.
func (s *Service) WaitWebhookTasks(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	go func() {
		s.webhookWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown stops accepting new asynchronous webhook tasks and waits for active ones until ctx expires.
func (s *Service) Shutdown(ctx context.Context) {
	if s == nil {
		return
	}
	s.webhookMu.Lock()
	s.webhookClosed = true
	s.webhookMu.Unlock()
	_ = s.WaitWebhookTasks(ctx)
}

func (s *Service) tgLog(ctx context.Context) *slog.Logger {
	if s != nil && s.logMgr != nil {
		return s.logMgr.Module("system")
	}
	return logging.L(ctx, "system")
}

func (s *Service) writeInternalError(w http.ResponseWriter, r *http.Request, op string, err error, clientMsg string) {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if err != nil {
		s.tgLog(ctx).ErrorContext(ctx, "telegram request failed", "op", op, "err", err.Error())
	}
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "服务器内部错误，请稍后重试"
	}
	httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"error": clientMsg})
}

func (s *Service) dispatchTelegramText(r *http.Request, chatID, userID, text, botToken string, settingsMain, tgCfg map[string]any) {
	ctx := r.Context()
	cmdCtx := tgCmdContext{
		s:            s,
		r:            r,
		ctx:          ctx,
		chatID:       chatID,
		userID:       userID,
		botToken:     botToken,
		settingsMain: settingsMain,
		tgCfg:        tgCfg,
	}

	if strings.HasPrefix(text, "/") {
		fields := strings.Fields(text)
		cmd := strings.ToLower(strings.Split(fields[0], "@")[0])
		args := fields[1:]

		switch cmd {
		case "/export", "/refresh", "/backup", "/rotate", "/workers", "/certs", "/restart":
			if allowed, rateReason := s.checkTelegramRateLimit(ctx, userID, tgCfg); !allowed {
				cmdCtx.reply("⏳ " + html.EscapeString(rateReason))
				return
			}
		}

		switch cmd {
		case "/start":
			s.tgRenderStart(ctx, botToken, chatID)
		case "/menu":
			s.tgRenderMenu(ctx, botToken, chatID, 0)
		case "/help":
			s.tgRenderHelp(ctx, botToken, chatID, 0)
		case "/id":
			cmdCtx.reply(fmt.Sprintf("🆔 User ID: <code>%s</code>\nChat ID: <code>%s</code>", html.EscapeString(userID), html.EscapeString(chatID)))
		case "/test":
			cmdCtx.reply("✅ Telegram Webhook 连接正常")
		case "/status", "/stats":
			s.tgRenderStats(ctx, botToken, chatID, 0)
		case "/info", "/detail":
			cmdCtx.handleInfo(args)
		case "/subs":
			s.tgRenderList(ctx, botToken, chatID, userID, 0, "sub", 0, "", tgCfg)
		case "/nodes":
			s.tgRenderList(ctx, botToken, chatID, userID, 0, "node", 0, "", tgCfg)
		case "/list":
			cmdCtx.handleList(args)
		case "/tags", "/tag":
			itemType := "node"
			if len(args) > 0 && strings.ToLower(strings.TrimSpace(args[0])) == "sub" {
				itemType = "sub"
			}
			s.tgRenderTagManage(ctx, botToken, chatID, 0, itemType)
		case "/trename":
			cmdCtx.handleTagRename(args)
		case "/bind":
			cmdCtx.handleBind(args)
		case "/import":
			s.tgHandleImportCmd(ctx, botToken, chatID, userID, args, settingsMain, tgCfg)
		case "/export":
			s.tgHandleExportCmd(ctx, botToken, chatID, args)
		case "/sort":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				cmdCtx.reply("⛔ 仅管理员可执行此命令")
				return
			}
			s.tgHandleSortCmd(ctx, botToken, chatID, args)
		case "/dup", "/dedup":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				cmdCtx.reply("⛔ 仅管理员可执行此命令")
				return
			}
			s.tgHandleDupCmd(ctx, botToken, chatID, args)
		case "/unbind":
			cmdCtx.handleUnbind()
		case "/enable", "/on", "/disable", "/off":
			cmdCtx.handleToggle(cmd, args)
		case "/rename":
			cmdCtx.handleRename(args)
		case "/delete", "/del", "/rm":
			cmdCtx.handleDelete(args)
		case "/copy", "/cp":
			cmdCtx.handleCopy(args)
		case "/profiles":
			s.tgRenderProfiles(r, botToken, chatID, 0, settingsMain, 0)
		case "/sub", "/subscription":
			cmdCtx.handleSub(args)
		case "/search", "/find":
			cmdCtx.handleSearch(args)
		case "/refresh":
			cmdCtx.handleRefresh()
		case "/backup":
			cmdCtx.handleBackup(args)
		case "/rotate":
			cmdCtx.handleRotate()
		case "/workers":
			cmdCtx.handleWorkers()
		case "/certs":
			cmdCtx.handleCerts()
		case "/restart":
			cmdCtx.handleRestart(args)
		case "/cancel":
			cmdCtx.reply("已取消当前操作")
		default:
			cmdCtx.reply("❓ 未知命令，发送 /help 查看帮助")
		}
		return
	}

	// Non-command message: ingest proxy URIs or http(s):// subscription URLs with rate-limiting.
	allowed, rateReason := s.checkTelegramRateLimit(ctx, userID, tgCfg)
	if !allowed {
		cmdCtx.reply("⏳ " + html.EscapeString(rateReason))
		return
	}

	s.tgHandlePlainTextImport(ctx, botToken, chatID, userID, text, tgCfg)
}
