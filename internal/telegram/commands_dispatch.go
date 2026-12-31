package telegram

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
)

type tgCmdContext struct {
	s            *Service
	r            *http.Request
	ctx          context.Context
	chatID       string
	userID       string
	botToken     string
	settingsMain map[string]any
	tgCfg        map[string]any
}

func (c tgCmdContext) reply(htmlMsg string) {
	if c.botToken != "" {
		_ = c.s.notifier.sendTelegramHTML(c.ctx, c.botToken, c.chatID, htmlMsg)
	}
}

func (s *Service) updateTelegramBoundProfileID(ctx context.Context, userID, profileID string) error {
	if s.settings == nil {
		return fmt.Errorf("settings repository unavailable")
	}
	return s.settings.UpdateMapAtomic(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		tgCfg, _ := cur["telegramPushConfig"].(map[string]any)
		tgSetBoundProfileID(cur, tgCfg, userID, profileID)
		return true, nil
	})
}

func parseTelegramResourceTargetArgs(args []string) (itemType, typeLabel string, targetArgs []string) {
	itemType = "node"
	typeLabel = "节点"
	targetArgs = args
	if len(targetArgs) >= 2 && strings.EqualFold(targetArgs[0], "sub") {
		itemType = "sub"
		typeLabel = "订阅"
		targetArgs = targetArgs[1:]
	}
	return itemType, typeLabel, targetArgs
}

func (c tgCmdContext) handleInfo(args []string) {
	if len(args) > 0 {
		itemType := "node"
		infoArgs := args
		if len(infoArgs) >= 2 && strings.EqualFold(infoArgs[0], "sub") {
			itemType = "sub"
			infoArgs = infoArgs[1:]
		}
		if idx, err := parsePositiveIndex(infoArgs[0]); err == nil {
			c.s.tgRenderItemActions(c.ctx, c.botToken, c.chatID, c.userID, 0, itemType, idx-1, c.tgCfg)
			return
		}
	}
	c.s.tgRenderStats(c.ctx, c.botToken, c.chatID, 0)
}

func (c tgCmdContext) handleList(args []string) {
	if len(args) > 0 {
		arg := strings.ToLower(strings.TrimSpace(args[0]))
		if arg == "node" || arg == "节点" {
			c.s.tgRenderList(c.ctx, c.botToken, c.chatID, c.userID, 0, "node", 0, "", c.tgCfg)
			return
		}
		if arg == "sub" || arg == "airport" || arg == "subscription" || arg == "订阅" || arg == "机场" {
			c.s.tgRenderList(c.ctx, c.botToken, c.chatID, c.userID, 0, "sub", 0, "", c.tgCfg)
			return
		}
	}
	c.s.tgRenderListTypeSelector(c.ctx, c.botToken, c.chatID, 0)
}

func (c tgCmdContext) handleTagRename(args []string) {
	if len(args) < 2 {
		c.reply("✏️ <b>重命名标签</b>\n\n用法：<code>/trename 旧标签名 新标签名</code>\n例：<code>/trename 导入 香港节点</code>")
		return
	}
	oldName := args[0]
	newName := strings.TrimSpace(strings.Join(args[1:], " "))
	n := c.s.tgApplyTagOperation(c.ctx, "node", oldName, "rename", newName)
	n += c.s.tgApplyTagOperation(c.ctx, "sub", oldName, "rename", newName)
	if n > 0 {
		c.reply(fmt.Sprintf("✅ 已将标签 <b>%s</b> 重命名为 <b>%s</b>（%d 项）", html.EscapeString(oldName), html.EscapeString(newName), n))
		return
	}
	c.reply(fmt.Sprintf("⚠️ 未找到标签 <b>%s</b>", html.EscapeString(oldName)))
}

func (c tgCmdContext) handleBind(args []string) {
	if len(args) == 0 {
		c.s.tgRenderBindPanel(c.ctx, c.botToken, c.chatID, c.userID, 0, c.tgCfg)
		return
	}
	profs, err := c.s.data.ListProfiles(c.ctx)
	if err != nil {
		c.reply("❌ 读取订阅组列表失败: " + html.EscapeString(err.Error()))
		return
	}
	matched := tgProfileMatchQuery(profs, strings.Join(args, " "))
	if matched == nil {
		c.reply("⚠️ 未找到指定的订阅组")
		return
	}
	if err := c.s.updateTelegramBoundProfileID(c.ctx, c.userID, httpx.TrimmedStr(matched, "id")); err != nil {
		c.reply("❌ 绑定默认订阅组失败: " + html.EscapeString(err.Error()))
		return
	}
	c.reply(fmt.Sprintf("✅ 已绑定默认订阅组：<b>%s</b>", html.EscapeString(httpx.TrimmedStr(matched, "name"))))
}

func (c tgCmdContext) handleUnbind() {
	if err := c.s.updateTelegramBoundProfileID(c.ctx, c.userID, ""); err != nil {
		c.reply("❌ 解除绑定失败: " + html.EscapeString(err.Error()))
		return
	}
	c.reply("✅ 已解除绑定")
}

func (c tgCmdContext) handleToggle(cmd string, args []string) {
	wantEnabled := cmd == "/enable" || cmd == "/on"
	if len(args) == 0 {
		c.reply(fmt.Sprintf("用法: <code>%s [sub] &lt;序号[,序号2]|all|全部|ID&gt;</code>", cmd))
		return
	}
	if strings.EqualFold(args[0], "all") || args[0] == "全部" {
		if !isTelegramAdminCommandAllowed(c.userID, c.chatID, c.settingsMain, c.tgCfg) {
			c.reply("⛔ 仅管理员可执行全量启停操作")
			return
		}
		n := c.s.tgSetAllEnabled(c.ctx, wantEnabled)
		if wantEnabled {
			c.reply(fmt.Sprintf("✅ 已全部启用（变更 %d 项）", n))
		} else {
			c.reply(fmt.Sprintf("⛔ 已全部禁用（变更 %d 项）", n))
		}
		return
	}

	itemType, typeLabel, targetArgs := parseTelegramResourceTargetArgs(args)
	all, err := c.s.data.ListResources(c.ctx)
	if err != nil {
		c.reply("❌ 读取资源列表失败: " + html.EscapeString(err.Error()))
		return
	}
	items := tgFilterByType(all, itemType)
	targets, isAll := tgParseTargetItems(targetArgs, items)
	if isAll && !isTelegramAdminCommandAllowed(c.userID, c.chatID, c.settingsMain, c.tgCfg) {
		c.reply("⛔ 仅管理员可执行全量启停操作")
		return
	}
	if len(targets) == 0 {
		c.reply(fmt.Sprintf("⚠️ 未匹配到有效%s，请输入序号（如 1,3）、ID 或 all", typeLabel))
		return
	}
	for _, it := range targets {
		it["enabled"] = wantEnabled
	}
	var saveErr error
	if itemType == "sub" {
		saveErr = c.s.data.PutManySubscriptions(c.ctx, targets)
	} else {
		saveErr = c.s.data.PutManyManualNodes(c.ctx, targets)
	}
	if saveErr != nil {
		c.reply("❌ 更新状态失败: " + html.EscapeString(saveErr.Error()))
		return
	}
	repo.InvalidateNodeCaches(c.ctx, c.s.cache, c.s.data)
	if wantEnabled {
		c.reply(fmt.Sprintf("✅ 已启用 <b>%d</b> 个%s", len(targets), typeLabel))
	} else {
		c.reply(fmt.Sprintf("⛔ 已禁用 <b>%d</b> 个%s", len(targets), typeLabel))
	}
}

func (c tgCmdContext) handleRename(args []string) {
	itemType := "node"
	renameArgs := args
	if len(renameArgs) >= 3 && strings.EqualFold(renameArgs[0], "sub") {
		itemType = "sub"
		renameArgs = renameArgs[1:]
	}
	if len(renameArgs) < 2 {
		c.reply("✏️ 用法：<code>/rename 序号 新名称</code> 或 <code>/rename sub 序号 新名称</code>")
		return
	}
	idx, err := parsePositiveIndex(renameArgs[0])
	newName := strings.TrimSpace(strings.Join(renameArgs[1:], " "))
	if err != nil || newName == "" {
		c.reply("⚠️ 请输入有效序号和新名称")
		return
	}
	all, err := c.s.data.ListResources(c.ctx)
	if err != nil {
		c.reply("❌ 读取资源列表失败: " + html.EscapeString(err.Error()))
		return
	}
	items := tgFilterByType(all, itemType)
	if idx-1 >= len(items) {
		c.reply("⚠️ 序号超出范围")
		return
	}
	items[idx-1]["name"] = newName
	var saveErr error
	if itemType == "sub" {
		saveErr = c.s.data.PutSubscription(c.ctx, items[idx-1])
	} else {
		saveErr = c.s.data.PutManualNode(c.ctx, items[idx-1])
	}
	if saveErr != nil {
		c.reply("❌ 重命名保存失败: " + html.EscapeString(saveErr.Error()))
		return
	}
	repo.InvalidateNodeCaches(c.ctx, c.s.cache, c.s.data)
	c.reply(fmt.Sprintf("✅ 已重命名为 <b>%s</b>", html.EscapeString(newName)))
}

func (c tgCmdContext) handleDelete(args []string) {
	if !isTelegramAdminCommandAllowed(c.userID, c.chatID, c.settingsMain, c.tgCfg) {
		c.reply("⛔ 仅管理员可执行此命令")
		return
	}
	if len(args) == 0 {
		c.reply("用法: <code>/delete [sub] &lt;序号[,序号2]|all|全部|ID&gt;</code>")
		return
	}
	itemType, typeLabel, targetArgs := parseTelegramResourceTargetArgs(args)
	all, err := c.s.data.ListResources(c.ctx)
	if err != nil {
		c.reply("❌ 读取资源列表失败: " + html.EscapeString(err.Error()))
		return
	}
	items := tgFilterByType(all, itemType)
	targets, _ := tgParseTargetItems(targetArgs, items)
	if len(targets) == 0 {
		c.reply(fmt.Sprintf("⚠️ 未匹配到有效%s，请输入序号（如 1,3）、ID 或 all", typeLabel))
		return
	}
	var ids []string
	for _, it := range targets {
		if id := httpx.TrimmedStr(it, "id"); id != "" {
			ids = append(ids, id)
		}
	}
	var delErr error
	if itemType == "sub" {
		_, delErr = c.s.data.DeleteSubscriptionsAndPruneProfiles(c.ctx, ids)
	} else {
		_, delErr = c.s.data.DeleteManualNodesAndPruneProfiles(c.ctx, ids)
	}
	if delErr != nil {
		c.reply("❌ 删除失败: " + html.EscapeString(delErr.Error()))
		return
	}
	repo.InvalidateNodeCaches(c.ctx, c.s.cache, c.s.data)
	c.reply(fmt.Sprintf("🗑️ 已删除 <b>%d</b> 个%s", len(ids), typeLabel))
}

func (c tgCmdContext) handleCopy(args []string) {
	if len(args) == 0 {
		c.reply("用法: <code>/copy [sub] &lt;序号[,序号2]|all|全部|ID&gt;</code>")
		return
	}
	itemType, typeLabel, targetArgs := parseTelegramResourceTargetArgs(args)
	all, err := c.s.data.ListResources(c.ctx)
	if err != nil {
		c.reply("❌ 读取资源列表失败: " + html.EscapeString(err.Error()))
		return
	}
	items := tgFilterByType(all, itemType)
	targets, _ := tgParseTargetItems(targetArgs, items)
	if len(targets) == 0 {
		c.reply(fmt.Sprintf("⚠️ 未匹配到有效%s，请输入序号（如 1,3）、ID 或 all", typeLabel))
		return
	}
	var links []string
	for _, it := range targets {
		if u := httpx.TrimmedStr(it, "url"); u != "" {
			links = append(links, u)
		}
	}
	if len(links) == 0 {
		c.reply(fmt.Sprintf("⚠️ 匹配的%s没有可复制的链接", typeLabel))
		return
	}
	joined := strings.Join(links, "\n")
	runes := []rune(joined)
	const chunkSize = 3000
	if len(runes) <= chunkSize {
		c.reply(fmt.Sprintf("📋 <b>%s链接 (%d)</b>\n\n<code>%s</code>", typeLabel, len(links), html.EscapeString(joined)))
		return
	}
	totalChunks := (len(runes) + chunkSize - 1) / chunkSize
	for ci := 0; ci < totalChunks; ci++ {
		start := ci * chunkSize
		end := min(start+chunkSize, len(runes))
		c.reply(fmt.Sprintf("📋 <b>%s链接 (%d) [%d/%d]</b>\n\n<code>%s</code>",
			typeLabel, len(links), ci+1, totalChunks, html.EscapeString(string(runes[start:end]))))
	}
}

func (c tgCmdContext) handleSub(args []string) {
	if len(args) == 0 {
		c.s.tgRenderSubLinks(c.r, c.botToken, c.chatID, 0, c.settingsMain)
		return
	}
	origin := strings.TrimRight(auth.ResolvePublicOrRequestOrigin(c.r, c.s.publicURL), "/")
	subPath := httpx.TrimmedStr(c.settingsMain, "profileToken")
	if subPath == "" {
		subPath = "sub"
	}
	query := strings.TrimSpace(strings.Join(args, " "))
	subs, _ := c.s.data.ListAllUserSubscriptions(c.ctx, time.Now().UnixMilli())
	for _, us := range subs {
		if strings.EqualFold(strings.TrimSpace(us.UserID), query) ||
			strings.EqualFold(strings.TrimSpace(us.DisplayName), query) ||
			strings.EqualFold(strings.TrimSpace(us.Token), query) {
			subURL := fmt.Sprintf("/%s/%s", subPath, us.Token)
			if origin != "" {
				subURL = origin + subURL
			}
			label := strings.TrimSpace(us.DisplayName)
			if label == "" {
				label = us.UserID
			}
			c.reply(fmt.Sprintf("🔗 <b>%s</b>\n<code>%s</code>", html.EscapeString(label), html.EscapeString(subURL)))
			return
		}
	}
	profs, _ := c.s.data.ListProfiles(c.ctx)
	if matched := tgProfileMatchQuery(profs, query); matched != nil {
		planID := httpx.TrimmedStr(matched, "id")
		name := httpx.TrimmedStr(matched, "name")
		if name == "" {
			name = planID
		}
		var matchedTok string
		for _, us := range subs {
			if us.PlanID == planID && strings.TrimSpace(us.Token) != "" {
				matchedTok = strings.TrimSpace(us.Token)
				break
			}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "📁 <b>%s</b>\n", html.EscapeString(name))
		if matchedTok != "" {
			subURL := fmt.Sprintf("/%s/%s", subPath, matchedTok)
			if origin != "" {
				subURL = origin + subURL
			}
			fmt.Fprintf(&b, "<code>%s</code>", html.EscapeString(subURL))
		} else {
			b.WriteString("⚠️ 该方案暂未绑定用户，请在面板「订阅管理 → 用户」将该方案绑定给用户后获取链接。")
		}
		c.reply(b.String())
		return
	}
	c.reply(fmt.Sprintf("🔗 订阅链接:\n<code>%s/%s/%s</code>", html.EscapeString(origin), html.EscapeString(subPath), html.EscapeString(query)))
}

func (c tgCmdContext) handleSearch(args []string) {
	if len(args) == 0 {
		c.reply("用法: <code>/search &lt;关键词&gt;</code>")
		return
	}
	kw := strings.ToLower(strings.Join(args, " "))
	resources, err := c.s.data.ListResources(c.ctx)
	if err != nil {
		c.reply("❌ 读取资源列表失败: " + html.EscapeString(err.Error()))
		return
	}
	nodeIdx, subIdx := 0, 0
	var hits []string
	for _, it := range resources {
		isSub := repo.IsRemoteSubscriptionRecord(it)
		var idx int
		typeIcon := "🚀"
		if isSub {
			subIdx++
			idx = subIdx
			typeIcon = "📡"
		} else {
			nodeIdx++
			idx = nodeIdx
		}
		name := httpx.StrVal(it, "name")
		urlVal := httpx.StrVal(it, "url")
		if strings.Contains(strings.ToLower(name), kw) || strings.Contains(strings.ToLower(urlVal), kw) {
			statusIcon := "✅"
			if !tgItemEnabled(it) {
				statusIcon = "⛔"
			}
			if name == "" {
				name = "未命名"
			}
			hits = append(hits, fmt.Sprintf("• %s %s <b>#%d</b> %s <code>%s</code>",
				statusIcon, typeIcon, idx, html.EscapeString(name), html.EscapeString(tgItemProtocol(it))))
		}
	}
	if len(hits) == 0 {
		c.reply("🔍 未找到匹配条目")
		return
	}
	totalHits := len(hits)
	suffix := ""
	if totalHits > 20 {
		hits = hits[:20]
		suffix = fmt.Sprintf("\n\n… 仅展示前 20 条（共 %d 条匹配）", totalHits)
	}
	c.reply(fmt.Sprintf("🔍 <b>搜索结果 (%d)</b>\n\n%s%s", totalHits, strings.Join(hits, "\n"), suffix))
}

func (c tgCmdContext) handleRefresh() {
	if c.s.cron != nil {
		summary, err := c.s.cron.RunSubscriptionsSilent(c.ctx, true)
		if err != nil {
			c.reply("❌ 刷新失败: " + html.EscapeString(err.Error()))
			return
		}
		c.reply(fmt.Sprintf("🔄 <b>订阅刷新完成</b>\n成功: <b>%v</b> / 失败: <b>%v</b> / 跳过: <b>%v</b>（共 %v）",
			summary["refreshed"], summary["failed"], summary["skipped"], summary["total"]))
		return
	}
	repo.InvalidateNodeCaches(c.ctx, c.s.cache, c.s.data)
	c.reply("🔄 已清理节点缓存")
}

func (c tgCmdContext) handleBackup(args []string) {
	if !isTelegramAdminCommandAllowed(c.userID, c.chatID, c.settingsMain, c.tgCfg) {
		c.reply("⛔ 仅管理员可执行此命令")
		return
	}
	if c.s.backup == nil {
		c.reply("❌ 备份服务未初始化")
		return
	}
	target := ""
	if len(args) > 0 {
		target = strings.ToLower(strings.TrimSpace(args[0]))
	}
	switch target {
	case "r2":
		res, err := c.s.backup.RunR2BackupDefault(c.ctx, "telegram")
		if err != nil {
			c.reply("❌ R2 备份失败: " + html.EscapeString(err.Error()))
			return
		}
		c.reply(fmt.Sprintf("💾 <b>R2 备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
	case "webdav":
		res, err := c.s.backup.RunWebdavBackupDefault(c.ctx, "telegram")
		if err != nil {
			c.reply("❌ WebDAV 备份失败: " + html.EscapeString(err.Error()))
			return
		}
		c.reply(fmt.Sprintf("💾 <b>WebDAV 备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
	case "":
		wdCfg, _ := c.settingsMain["webdavBackup"].(map[string]any)
		r2Cfg, _ := c.settingsMain["r2Backup"].(map[string]any)
		wdEnabled, _ := wdCfg["enabled"].(bool)
		r2Enabled, _ := r2Cfg["enabled"].(bool)
		if !wdEnabled && !r2Enabled {
			c.reply("⚠️ 未启用任何云端备份（WebDAV / Cloudflare R2），请先在 Web 面板开启，或使用 <code>/backup webdav</code> / <code>/backup r2</code> 手动指定。")
			return
		}
		var lines []string
		if wdEnabled {
			if res, err := c.s.backup.RunWebdavBackupDefault(c.ctx, "telegram"); err != nil {
				lines = append(lines, "❌ WebDAV 备份失败: "+html.EscapeString(err.Error()))
			} else {
				lines = append(lines, fmt.Sprintf("✅ WebDAV: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
			}
		}
		if r2Enabled {
			if res, err := c.s.backup.RunR2BackupDefault(c.ctx, "telegram"); err != nil {
				lines = append(lines, "❌ R2 备份失败: "+html.EscapeString(err.Error()))
			} else {
				lines = append(lines, fmt.Sprintf("✅ Cloudflare R2: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
			}
		}
		c.reply("💾 <b>备份结果</b>\n" + strings.Join(lines, "\n"))
	default:
		c.reply("❓ 用法: /backup [webdav|r2]")
	}
}

func (c tgCmdContext) handleWorkers() {
	if c.s.agent == nil {
		c.reply("⚠️ Agent Hub 未启用")
		return
	}
	workers := c.s.agent.ListWorkerSummaries()
	if len(workers) == 0 {
		c.reply("🖥️ 当前暂无接入的代理主机")
		return
	}
	var lines []string
	onlineCnt := 0
	for _, wk := range workers {
		if wk.Online {
			onlineCnt++
		}
		icon := "🟢"
		if !wk.Online {
			icon = "🔴"
		}
		name := strings.TrimSpace(wk.Name)
		if name == "" {
			name = wk.ID
		}
		meta := []string{}
		if wk.Region != "" {
			meta = append(meta, wk.Region)
		}
		if xr := wk.Cores["xray"]; xr.Installed {
			if xr.Running {
				meta = append(meta, "Xray✓")
			} else {
				meta = append(meta, "Xray✗")
			}
		}
		if sb := wk.Cores["sing-box"]; sb.Installed {
			if sb.Running {
				meta = append(meta, "sing-box✓")
			} else {
				meta = append(meta, "sing-box✗")
			}
		}
		line := fmt.Sprintf("%s <b>%s</b> (<code>%s</code>)", icon, html.EscapeString(name), html.EscapeString(wk.ID))
		if len(meta) > 0 {
			line += " · " + html.EscapeString(strings.Join(meta, " "))
		}
		if wk.LastError != "" {
			errSnip := wk.LastError
			if len([]rune(errSnip)) > 80 {
				errSnip = tgTruncateRunes(errSnip, 80)
			}
			line += "\n   ⚠️ " + html.EscapeString(errSnip)
		}
		lines = append(lines, line)
	}
	c.reply(fmt.Sprintf("🖥️ <b>主机状态（在线 %d / 总计 %d）</b>\n\n%s", onlineCnt, len(workers), strings.Join(lines, "\n")))
}

func (c tgCmdContext) handleCerts() {
	if c.s.agent == nil {
		c.reply("⚠️ Agent Hub 未启用")
		return
	}
	certs := c.s.agent.ListCertSummaries()
	if len(certs) == 0 {
		c.reply("🔐 当前暂无托管或主机 TLS 证书记录")
		return
	}
	var lines []string
	limit := min(len(certs), 25)
	for _, cert := range certs[:limit] {
		icon := "🟢"
		if cert.DaysLeft < 0 {
			icon = "🔴"
		} else if cert.DaysLeft <= 7 {
			icon = "🟡"
		}
		src := "Master"
		if cert.Source == "worker" && cert.WorkerName != "" {
			src = "Worker:" + cert.WorkerName
		}
		lines = append(lines, fmt.Sprintf("%s <code>%s</code> · <b>%d 天</b> (%s)", icon, html.EscapeString(cert.Domain), cert.DaysLeft, html.EscapeString(src)))
	}
	c.reply("🔐 <b>TLS 证书状态</b>\n\n" + strings.Join(lines, "\n"))
}

func (c tgCmdContext) handleRestart(args []string) {
	if !isTelegramAdminCommandAllowed(c.userID, c.chatID, c.settingsMain, c.tgCfg) {
		c.reply("⛔ 仅管理员可执行此命令")
		return
	}
	if c.s.agent == nil {
		c.reply("⚠️ Agent Hub 未启用")
		return
	}
	if len(args) == 0 {
		c.reply("❓ 用法: <code>/restart &lt;主机名称或ID&gt; [xray|singbox]</code>")
		return
	}
	coreArg := ""
	if len(args) > 1 {
		coreArg = args[1]
	}
	wName, action, err := c.s.agent.DispatchRestartCommand(args[0], coreArg)
	if err != nil {
		c.reply("❌ 重启指令下发失败: " + html.EscapeString(err.Error()))
		return
	}
	c.reply(fmt.Sprintf("🔄 已向主机 <b>%s</b> 下发 <code>%s</code> 指令", html.EscapeString(wName), html.EscapeString(action)))
}
