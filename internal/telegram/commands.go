package telegram

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/notify"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

const tgMaxFileBytes = 5 * 1024 * 1024

var tgURLMatchRe = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

func isTelegramAdminCommandAllowed(userID, chatID string, settingsMain, tgCfg map[string]any) bool {
	if !httpx.ToBoolFlag(tgCfg["allowAllUsers"]) {
		return true
	}
	allowedIDs := httpx.ToStringSlice(tgCfg["allowedUserIds"])
	for _, id := range allowedIDs {
		if strings.TrimSpace(id) == userID {
			return true
		}
	}
	notifCfg := ResolveNotificationSettings(settingsMain)
	if notifCfg.Telegram.ChatID != "" && (userID == notifCfg.Telegram.ChatID || chatID == notifCfg.Telegram.ChatID) {
		return true
	}
	return false
}

func tgExtractSubURLs(text string) []string {
	matches := tgURLMatchRe.FindAllString(text, -1)
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		cleaned := strings.TrimRight(m, ".,;!?)]}>\"'")
		if cleaned == "" || !repo.IsValidHTTPURL(cleaned) {
			continue
		}
		if _, dup := seen[cleaned]; dup {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

func tgParseTargetItems(args []string, items []map[string]any) ([]map[string]any, bool) {
	if len(args) == 0 {
		return nil, false
	}
	joined := strings.TrimSpace(strings.Join(args, " "))
	if strings.EqualFold(joined, "all") || joined == "全部" {
		return items, true
	}
	tokens := strings.FieldsFunc(joined, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '，'
	})
	seenID := make(map[string]struct{})
	var out []map[string]any
	addItem := func(it map[string]any) {
		id := httpx.TrimmedStr(it, "id")
		if id != "" {
			if _, dup := seenID[id]; dup {
				return
			}
			seenID[id] = struct{}{}
		}
		out = append(out, it)
	}
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if idx, err := strconv.Atoi(tok); err == nil && idx >= 1 && idx <= len(items) {
			addItem(items[idx-1])
			continue
		}
		for _, it := range items {
			if strings.EqualFold(httpx.TrimmedStr(it, "id"), tok) {
				addItem(it)
				break
			}
		}
	}
	return out, false
}

func tgNodeDedupFingerprint(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	ir := core.ParseURLToNodeIRRaw(trimmed)
	if ir == nil {
		if hIdx := strings.IndexByte(trimmed, '#'); hIdx != -1 {
			return trimmed[:hIdx]
		}
		return trimmed
	}
	authTok := ""
	if ir.Auth != nil {
		switch {
		case ir.Auth.UUID != "":
			authTok = ir.Auth.UUID
		case ir.Auth.Password != "":
			authTok = ir.Auth.Password
		case ir.Auth.PSK != "":
			authTok = ir.Auth.PSK
		case ir.Auth.PrivateKey != "":
			authTok = ir.Auth.PrivateKey
		}
	}
	return fmt.Sprintf("%s|%s|%d|%s", strings.ToLower(ir.Protocol), strings.ToLower(ir.Server), ir.Port, authTok)
}

func (s *Service) tgImportMixedContent(ctx context.Context, rawText, userID, tagName string, extractSubURLs bool, tgCfg map[string]any) (addedNodes, addedSubs, skippedDups int, err error) {
	existing, err := s.data.ListResources(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	seenURLs := make(map[string]struct{}, len(existing))
	for _, it := range existing {
		if u := httpx.TrimmedStr(it, "url"); u != "" {
			seenURLs[u] = struct{}{}
		}
	}
	maxSort := repo.MaxSortIndex(existing)

	nodes := core.ExtractValidNodes(rawText)
	if len(nodes) == 0 {
		if dec, decErr := core.DecodeAtobNormalized(strings.TrimSpace(rawText)); decErr == nil && strings.TrimSpace(dec) != "" {
			nodes = core.ExtractValidNodes(dec)
		}
	}

	var subURLs []string
	if extractSubURLs {
		subURLs = tgExtractSubURLs(rawText)
	}

	nowStr := httpx.NowISO()
	cst := time.FixedZone("UTC+8", 8*3600)
	if tagName == "" {
		tagName = "TG-导入-" + time.Now().In(cst).Format("2006-01-02_15:04")
	}
	newNodes := make([]map[string]any, 0, len(nodes))
	newSubs := make([]map[string]any, 0, len(subURLs))
	var addedNodeIDs, addedSubIDs []string
	nextSortOffset := 0

	for _, u := range nodes {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if _, dup := seenURLs[u]; dup {
			skippedDups++
			continue
		}
		seenURLs[u] = struct{}{}
		info := core.ParseNodeInfo(u)
		name := strings.TrimSpace(info.Name)
		if name == "" {
			if idx := strings.LastIndex(u, "#"); idx >= 0 && idx+1 < len(u) {
				name = strings.TrimSpace(u[idx+1:])
			}
		}
		if name == "" {
			name = fmt.Sprintf("TG-%d", addedNodes+1)
		}
		id := httpx.RandomUUID()
		nextSortOffset++
		newNodes = append(newNodes, map[string]any{
			"id":               id,
			"name":             name,
			"url":              u,
			"enabled":          true,
			"sortIndex":        maxSort + float64(nextSortOffset),
			"tags":             []string{tagName},
			"source":           "telegram",
			"telegram_user_id": userID,
			"createdAt":        nowStr,
		})
		addedNodeIDs = append(addedNodeIDs, id)
		addedNodes++
	}

	for _, su := range subURLs {
		if _, dup := seenURLs[su]; dup {
			skippedDups++
			continue
		}
		seenURLs[su] = struct{}{}
		id := httpx.RandomUUID()
		nextSortOffset++
		newSubs = append(newSubs, map[string]any{
			"id":               id,
			"name":             "TG 订阅 " + time.Now().In(cst).Format("01-02 15:04"),
			"url":              su,
			"enabled":          true,
			"sortIndex":        maxSort + float64(nextSortOffset),
			"tags":             []string{tagName},
			"source":           "telegram",
			"telegram_user_id": userID,
			"createdAt":        nowStr,
		})
		addedSubIDs = append(addedSubIDs, id)
		addedSubs++
	}

	if len(newNodes) > 0 || len(newSubs) > 0 {
		if len(newNodes) > 0 {
			if err := s.data.PutManyManualNodes(ctx, newNodes); err != nil {
				return 0, 0, skippedDups, err
			}
		}
		if len(newSubs) > 0 {
			if err := s.data.PutManySubscriptions(ctx, newSubs); err != nil {
				return 0, 0, skippedDups, err
			}
		}
		if len(addedNodeIDs) > 0 && tgCfg != nil {
			s.tgAutoLinkToBoundProfile(ctx, userID, tgCfg, "manualNodes", addedNodeIDs)
		}
		if len(addedSubIDs) > 0 && tgCfg != nil {
			s.tgAutoLinkToBoundProfile(ctx, userID, tgCfg, "subscriptions", addedSubIDs)
		}
		repo.InvalidateNodeCaches(ctx, s.cache, s.data)
	}
	return addedNodes, addedSubs, skippedDups, nil
}

func (s *Service) tgHandlePlainTextImport(ctx context.Context, botToken, chatID, userID, text string, tgCfg map[string]any) {
	reply := func(msg string) {
		if botToken != "" {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, msg)
		}
	}
	addedNodes, addedSubs, skippedDups, err := s.tgImportMixedContent(ctx, text, userID, "", true, tgCfg)
	if err != nil {
		reply("❌ 导入失败: " + html.EscapeString(err.Error()))
		return
	}
	if addedNodes == 0 && addedSubs == 0 {
		if skippedDups > 0 {
			reply(fmt.Sprintf("⚠️ 跳过 <b>%d</b> 个重复项，未发现新增节点或订阅链接", skippedDups))
			return
		}
		reply("ℹ️ 未识别到有效代理节点链接或订阅地址，发送 /help 查看可用命令。")
		return
	}
	reply(fmt.Sprintf("✅ 导入完成\n新增节点: <b>%d</b> | 新增订阅: <b>%d</b> | 跳过重复: <b>%d</b>", addedNodes, addedSubs, skippedDups))
}

func (s *Service) tgHandleDocumentMessage(ctx context.Context, botToken, chatID, userID string, msg map[string]any, tgCfg map[string]any) {
	reply := func(text string) {
		if botToken != "" {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, text)
		}
	}
	if allowed, rateReason := s.checkTelegramRateLimit(ctx, userID, tgCfg); !allowed {
		reply("⏳ " + html.EscapeString(rateReason))
		return
	}
	doc, _ := msg["document"].(map[string]any)
	if doc == nil {
		return
	}
	if sz, ok := repo.ToInt64(doc["file_size"]); ok && sz > tgMaxFileBytes {
		reply("⚠️ 文件超过 5MB 大小限制")
		return
	}
	fileID := httpx.TrimmedStr(doc, "file_id")
	if fileID == "" {
		return
	}
	res := callTelegramBotAPI(ctx, s.notifier.telegramHTTPClient(10*time.Second), s.notifier.telegramBaseURL(), botToken, "getFile", map[string]any{
		"file_id": fileID,
	})
	if !res.Ok {
		reply("❌ 获取文件信息失败: " + html.EscapeString(res.Error))
		return
	}
	rawMap, _ := res.Raw.(map[string]any)
	resultMap, _ := rawMap["result"].(map[string]any)
	filePath := httpx.TrimmedStr(resultMap, "file_path")
	if filePath == "" {
		reply("❌ 无法获取 Telegram 文件路径")
		return
	}
	dlURL := strings.TrimRight(s.notifier.telegramBaseURL(), "/") + "/file/bot" + botToken + "/" + strings.TrimLeft(filePath, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		reply("❌ 构造下载请求失败")
		return
	}
	client := s.notifier.telegramHTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		reply("❌ 下载文件失败: " + html.EscapeString(notify.SanitizeTelegramError(err)))
		return
	}
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, tgMaxFileBytes+1))
	_ = resp.Body.Close()
	if readErr != nil || len(bodyBytes) > tgMaxFileBytes {
		reply("⚠️ 文件过大或读取失败")
		return
	}
	cst := time.FixedZone("UTC+8", 8*3600)
	fileName := httpx.TrimmedStr(doc, "file_name")
	if fileName == "" {
		fileName = "file"
	}
	safeFileTag := strings.ReplaceAll(fileName, " ", "_")
	tagName := fmt.Sprintf("TG-%s-%s", safeFileTag, time.Now().In(cst).Format("2006-01-02"))
	addedNodes, addedSubs, skippedDups, err := s.tgImportMixedContent(ctx, string(bodyBytes), userID, tagName, true, tgCfg)
	if err != nil {
		reply("❌ 文件导入失败: " + html.EscapeString(err.Error()))
		return
	}
	reply(fmt.Sprintf("📄 文件 <code>%s</code> 导入完成\n新增节点: <b>%d</b> | 新增订阅: <b>%d</b> | 跳过重复: <b>%d</b>",
		html.EscapeString(fileName), addedNodes, addedSubs, skippedDups))
}

func (s *Service) tgHandleImportCmd(ctx context.Context, botToken, chatID, userID string, args []string, settingsMain, tgCfg map[string]any) {
	reply := func(text string) {
		if botToken != "" {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, text)
		}
	}
	if len(args) == 0 {
		reply("用法: <code>/import &lt;订阅URL|Base64内容&gt;</code>")
		return
	}
	if allowed, rateReason := s.checkTelegramRateLimit(ctx, userID, tgCfg); !allowed {
		reply("⏳ " + html.EscapeString(rateReason))
		return
	}
	raw := strings.TrimSpace(strings.Join(args, " "))
	if repo.IsValidRemoteSubscriptionURL(raw) {
		policy := s.notifier.getOutboundPolicy()
		res := subscription.FetchSubscription(ctx, map[string]any{"url": raw}, subscription.FetchSubscriptionOptions{
			InsecureSkipVerify: httpx.ToBoolFlag(settingsMain["skipCertVerify"]),
			AllowPrivate:       policy.AllowPrivate,
			Transport:          policy.Transport,
		})
		if !res.Success {
			reply("❌ 拉取远程导入源失败: " + html.EscapeString(res.Error))
			return
		}
		joined := strings.Join(res.Nodes, "\n")
		addedNodes, _, skippedDups, err := s.tgImportMixedContent(ctx, joined, userID, "", false, tgCfg)
		if err != nil {
			reply("❌ 导入失败: " + html.EscapeString(err.Error()))
			return
		}
		reply(fmt.Sprintf("✅ 远程导入完成\n新增节点: <b>%d</b> | 跳过重复: <b>%d</b>", addedNodes, skippedDups))
		return
	}
	addedNodes, addedSubs, skippedDups, err := s.tgImportMixedContent(ctx, raw, userID, "", true, tgCfg)
	if err != nil {
		reply("❌ 导入失败: " + html.EscapeString(err.Error()))
		return
	}
	reply(fmt.Sprintf("✅ 导入完成\n新增节点: <b>%d</b> | 新增订阅: <b>%d</b> | 跳过重复: <b>%d</b>", addedNodes, addedSubs, skippedDups))
}

func (s *Service) tgHandleExportCmd(ctx context.Context, botToken, chatID string, args []string) {
	reply := func(text string) {
		if botToken != "" {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, text)
		}
	}
	mode := "base64"
	if len(args) > 0 {
		arg := strings.ToLower(strings.TrimSpace(args[0]))
		if arg == "raw" || arg == "url" {
			mode = "raw"
		}
	}
	all, _ := s.data.ListResources(ctx)
	var urls []string
	for _, it := range all {
		if !repo.IsManualNodeRecord(it) || !tgItemEnabled(it) {
			continue
		}
		if u := httpx.TrimmedStr(it, "url"); u != "" {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		reply("📭 暂无已启用的手动节点可导出")
		return
	}
	payload := strings.Join(urls, "\n")
	if mode == "base64" {
		payload = core.UTF8ToBase64(payload)
	}
	const chunkSize = 3000
	runes := []rune(payload)
	for start := 0; start < len(runes); start += chunkSize {
		end := start + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		chunk := string(runes[start:end])
		reply("<pre>" + html.EscapeString(chunk) + "</pre>")
	}
}

func (s *Service) tgHandleSortCmd(ctx context.Context, botToken, chatID string, args []string) {
	reply := func(text string) {
		if botToken != "" {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, text)
		}
	}
	if len(args) == 0 {
		reply("用法: <code>/sort &lt;name|protocol|time|status&gt;</code>")
		return
	}
	sortKey := strings.ToLower(strings.TrimSpace(args[0]))
	nodes, _ := s.data.ListManualNodes(ctx)
	if len(nodes) == 0 {
		reply("📭 暂无手动节点可排序")
		return
	}
	switch sortKey {
	case "name":
		slices.SortStableFunc(nodes, func(a, b map[string]any) int {
			return cmp.Compare(strings.ToLower(httpx.TrimmedStr(a, "name")), strings.ToLower(httpx.TrimmedStr(b, "name")))
		})
	case "protocol":
		slices.SortStableFunc(nodes, func(a, b map[string]any) int {
			pi := core.ParseNodeInfo(httpx.TrimmedStr(a, "url")).Protocol
			pj := core.ParseNodeInfo(httpx.TrimmedStr(b, "url")).Protocol
			if c := cmp.Compare(pi, pj); c != 0 {
				return c
			}
			return cmp.Compare(strings.ToLower(httpx.TrimmedStr(a, "name")), strings.ToLower(httpx.TrimmedStr(b, "name")))
		})
	case "time":
		slices.SortStableFunc(nodes, func(a, b map[string]any) int {
			return cmp.Compare(httpx.TrimmedStr(b, "createdAt"), httpx.TrimmedStr(a, "createdAt"))
		})
	case "status":
		slices.SortStableFunc(nodes, func(a, b map[string]any) int {
			ei, ej := tgItemEnabled(a), tgItemEnabled(b)
			if ei != ej {
				if ei {
					return -1
				}
				return 1
			}
			return cmp.Compare(strings.ToLower(httpx.TrimmedStr(a, "name")), strings.ToLower(httpx.TrimmedStr(b, "name")))
		})
	default:
		reply("⚠️ 未知排序维度，可选：<code>name</code>、<code>protocol</code>、<code>time</code>、<code>status</code>")
		return
	}
	for idx, it := range nodes {
		it["sortIndex"] = idx
	}
	if err := s.data.PutManyManualNodes(ctx, nodes); err != nil {
		reply("❌ 排序保存失败: " + html.EscapeString(err.Error()))
		return
	}
	repo.InvalidateNodeCaches(ctx, s.cache, s.data)
	reply(fmt.Sprintf("✅ 已按 <code>%s</code> 重排 <b>%d</b> 个手动节点", html.EscapeString(sortKey), len(nodes)))
}

func (s *Service) tgFindDuplicateGroups(ctx context.Context) [][]map[string]any {
	nodes, _ := s.data.ListManualNodes(ctx)
	groupsMap := make(map[string][]map[string]any)
	var order []string
	for _, n := range nodes {
		fp := tgNodeDedupFingerprint(httpx.TrimmedStr(n, "url"))
		if fp == "" {
			continue
		}
		if _, exists := groupsMap[fp]; !exists {
			order = append(order, fp)
		}
		groupsMap[fp] = append(groupsMap[fp], n)
	}
	var dups [][]map[string]any
	for _, fp := range order {
		if len(groupsMap[fp]) > 1 {
			dups = append(dups, groupsMap[fp])
		}
	}
	return dups
}

func (s *Service) tgCleanDuplicates(ctx context.Context) int {
	groups := s.tgFindDuplicateGroups(ctx)
	var delIDs []string
	for _, g := range groups {
		for _, dup := range g[1:] {
			if id := httpx.TrimmedStr(dup, "id"); id != "" {
				delIDs = append(delIDs, id)
			}
		}
	}
	if len(delIDs) == 0 {
		return 0
	}
	_, _ = s.data.DeleteManualNodesAndPruneProfiles(ctx, delIDs)
	repo.InvalidateNodeCaches(ctx, s.cache, s.data)
	return len(delIDs)
}

func (s *Service) tgHandleDupCmd(ctx context.Context, botToken, chatID string, args []string) {
	if len(args) > 0 {
		sub := strings.ToLower(strings.TrimSpace(args[0]))
		if sub == "clean" || sub == "remove" {
			n := s.tgCleanDuplicates(ctx)
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("🧹 已清理 <b>%d</b> 个重复手动节点", n))
			return
		}
	}
	groups := s.tgFindDuplicateGroups(ctx)
	if len(groups) == 0 {
		_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, "✨ 未发现重复手动节点")
		return
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("🔍 发现 <b>%d</b> 组重复节点：\n\n", len(groups)))
	for i, g := range groups {
		if i >= 10 {
			sb.WriteString(fmt.Sprintf("\n... 以及另外 %d 组", len(groups)-10))
			break
		}
		sb.WriteString(fmt.Sprintf("%d. <b>%s</b> × %d\n", i+1, html.EscapeString(httpx.TrimmedStr(g[0], "name")), len(g)))
	}
	kb := tgInlineKeyboard([][]tgInlineButton{{
		{Text: "🧹 一键清理重复", CallbackData: "cmd_dup_clean"},
	}})
	_ = s.sendTelegramHTMLWithMarkup(ctx, botToken, chatID, sb.String(), kb)
}
