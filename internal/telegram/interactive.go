package telegram

import (
	"context"
	"fmt"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
	"html"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type tgInlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
}

func tgInlineKeyboard(rows [][]tgInlineButton) map[string]any {
	return map[string]any{
		"inline_keyboard": rows,
	}
}

func (s *Service) sendTelegramHTMLWithMarkup(ctx context.Context, botToken, chatID, htmlText string, markup map[string]any) tgAPIResult {
	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return callTelegramBotAPI(ctx, s.telegramHTTPClient(10*time.Second), s.telegramBaseURL(), botToken, "sendMessage", payload)
}

func (s *Service) editTelegramHTMLWithMarkup(ctx context.Context, botToken, chatID string, messageID int64, htmlText string, markup map[string]any) tgAPIResult {
	if messageID <= 0 {
		return s.sendTelegramHTMLWithMarkup(ctx, botToken, chatID, htmlText, markup)
	}
	payload := map[string]any{
		"chat_id":                  chatID,
		"message_id":               messageID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	res := callTelegramBotAPI(ctx, s.telegramHTTPClient(10*time.Second), s.telegramBaseURL(), botToken, "editMessageText", payload)
	if !res.Ok && !strings.Contains(strings.ToLower(res.Description), "message is not modified") {
		return s.sendTelegramHTMLWithMarkup(ctx, botToken, chatID, htmlText, markup)
	}
	return res
}

func (s *Service) answerTelegramCallback(ctx context.Context, botToken, cbID, text string, showAlert bool) {
	if cbID == "" || botToken == "" {
		return
	}
	payload := map[string]any{
		"callback_query_id": cbID,
	}
	if text != "" {
		payload["text"] = text
	}
	if showAlert {
		payload["show_alert"] = true
	}
	_ = callTelegramBotAPI(ctx, s.telegramHTTPClient(8*time.Second), s.telegramBaseURL(), botToken, "answerCallbackQuery", payload)
}

func tgSendOrEdit(s *Service, ctx context.Context, botToken, chatID string, messageID int64, htmlText string, markup map[string]any) {
	if botToken == "" || chatID == "" {
		return
	}
	if messageID > 0 {
		_ = s.editTelegramHTMLWithMarkup(ctx, botToken, chatID, messageID, htmlText, markup)
	} else {
		_ = s.sendTelegramHTMLWithMarkup(ctx, botToken, chatID, htmlText, markup)
	}
}

func tgTruncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-1]) + "…"
}

func tgEncodeCallbackArg(s string, maxBytes int) string {
	enc := url.QueryEscape(s)
	if len(enc) <= maxBytes {
		return enc
	}
	// Trim cleanly without cutting a %XX escape sequence in half.
	cut := enc[:maxBytes]
	if idx := strings.LastIndex(cut, "%"); idx >= 0 && len(cut)-idx < 3 {
		cut = cut[:idx]
	}
	return cut
}

func tgDecodeCallbackArg(s string) string {
	if decoded, err := url.QueryUnescape(s); err == nil {
		return decoded
	}
	return s
}

func tgItemEnabled(item map[string]any) bool {
	if v, ok := item["enabled"]; ok {
		return httpx.ToBoolFlag(v)
	}
	return true
}

func tgItemProtocol(item map[string]any) string {
	if repo.IsRemoteSubscriptionRecord(item) {
		return "订阅"
	}
	u := strings.TrimSpace(httpx.StrVal(item, "url"))
	if idx := strings.Index(u, "://"); idx > 0 {
		return strings.ToUpper(u[:idx])
	}
	return "UNKNOWN"
}

func tgItemTags(item map[string]any) []string {
	return repo.NormalizeTagArray(item["tags"])
}

func tgItemHasTag(item map[string]any, tag string) bool {
	for _, t := range tgItemTags(item) {
		if t == tag {
			return true
		}
	}
	return false
}

func tgFilterByType(all []map[string]any, itemType string) []map[string]any {
	out := make([]map[string]any, 0, len(all))
	for _, it := range all {
		isSub := repo.IsRemoteSubscriptionRecord(it)
		switch itemType {
		case "sub":
			if isSub {
				out = append(out, it)
			}
		case "node":
			if !isSub {
				out = append(out, it)
			}
		default:
			out = append(out, it)
		}
	}
	return out
}

func tgGetBoundProfileID(tgCfg map[string]any, userID string) string {
	if tgCfg == nil || userID == "" {
		return ""
	}
	if bp, ok := tgCfg["boundProfiles"].(map[string]any); ok && bp != nil {
		if v := httpx.TrimmedStr(bp, userID); v != "" {
			return v
		}
	}
	return httpx.TrimmedStr(tgCfg, "boundProfileId")
}

func tgSetBoundProfileID(settingsMain, tgCfg map[string]any, userID, profileID string) {
	if tgCfg == nil {
		tgCfg = map[string]any{}
	}
	bp, _ := tgCfg["boundProfiles"].(map[string]any)
	if bp == nil {
		bp = map[string]any{}
	}
	if profileID == "" {
		delete(bp, userID)
		if httpx.TrimmedStr(tgCfg, "boundProfileId") != "" {
			delete(tgCfg, "boundProfileId")
		}
	} else {
		bp[userID] = profileID
		tgCfg["autoBind"] = true
	}
	tgCfg["boundProfiles"] = bp
	settingsMain["telegramPushConfig"] = tgCfg
}

func tgFindProfileByID(profiles []map[string]any, id string) map[string]any {
	if id == "" {
		return nil
	}
	for _, p := range profiles {
		if httpx.StrVal(p, "id") == id {
			return p
		}
	}
	return nil
}

func tgProfilePublicID(profile map[string]any) string {
	return httpx.TrimmedStr(profile, "linkId")
}

func tgProfileSubURL(origin, subPath string, profile map[string]any) string {
	pubID := tgProfilePublicID(profile)
	if pubID == "" {
		return ""
	}
	cleanOrigin := strings.TrimRight(strings.TrimSpace(origin), "/")
	if cleanOrigin == "" {
		return fmt.Sprintf("/%s/%s", subPath, pubID)
	}
	return fmt.Sprintf("%s/%s/%s", cleanOrigin, subPath, pubID)
}

func tgProfileMatchQuery(profiles []map[string]any, query string) map[string]any {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	if idx, err := parsePositiveIndex(q); err == nil && idx-1 < len(profiles) {
		return profiles[idx-1]
	}
	for _, p := range profiles {
		if strings.EqualFold(httpx.TrimmedStr(p, "linkId"), q) ||
			strings.EqualFold(httpx.TrimmedStr(p, "id"), q) ||
			strings.EqualFold(httpx.TrimmedStr(p, "name"), q) {
			return p
		}
	}
	return nil
}

func tgProfileContainsID(profile map[string]any, field, itemID string) bool {
	if profile == nil || itemID == "" {
		return false
	}
	for _, id := range httpx.ToStringSlice(profile[field]) {
		if id == itemID {
			return true
		}
	}
	return false
}

func tgMenuKeyboard() map[string]any {
	return tgInlineKeyboard([][]tgInlineButton{
		{
			{Text: "🚀 节点列表", CallbackData: "cmd_list_node"},
			{Text: "📡 机场列表", CallbackData: "cmd_list_sub"},
			{Text: "📊 统计", CallbackData: "cmd_stats"},
		},
		{
			{Text: "🏷️ 标签管理", CallbackData: "tmls_node"},
			{Text: "🔗 绑定", CallbackData: "cmd_bind"},
			{Text: "🔍 搜索", CallbackData: "prompt_search"},
		},
		{
			{Text: "🔗 订阅链接", CallbackData: "cmd_sub"},
			{Text: "🔄 刷新订阅", CallbackData: "cmd_refresh"},
			{Text: "💾 备份", CallbackData: "cmd_backup"},
		},
		{
			{Text: "📁 订阅组", CallbackData: "cmd_profiles"},
			{Text: "❓ 帮助", CallbackData: "cmd_help"},
		},
		{
			{Text: "✅ 全启用", CallbackData: "cmd_enable_all"},
			{Text: "⛔ 全禁用", CallbackData: "cmd_disable_all"},
		},
		{
			{Text: "🗑️ 清空", CallbackData: "confirm_delete_all"},
		},
	})
}

func (s *Service) tgRenderMenu(ctx context.Context, botToken, chatID string, messageID int64) {
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, "📱 <b>快捷菜单</b>", tgMenuKeyboard())
}

func (s *Service) tgRenderStart(ctx context.Context, botToken, chatID string) {
	msg := "👋 <b>欢迎使用 MiHub Telegram Bot！</b>\n\n" +
		"通过这个 Bot，你可以：\n" +
		"• 📤 直接发送节点链接或机场订阅链接快速导入\n" +
		"• 📋 交互式管理节点、机场订阅与标签\n" +
		"• 🔗 一键获取订阅链接、刷新缓存与触发备份\n\n" +
		"点击下方按钮打开快捷菜单，或发送 /help 查看全部命令。"
	kb := tgInlineKeyboard([][]tgInlineButton{
		{{Text: "📱 打开快捷菜单", CallbackData: "cmd_menu"}},
	})
	_ = s.sendTelegramHTMLWithMarkup(ctx, botToken, chatID, msg, kb)
}

func (s *Service) tgRenderHelp(ctx context.Context, botToken, chatID string, messageID int64) {
	msg := "📖 <b>MiHub Bot 命令帮助</b>\n\n" +
		"<b>📤 快速导入</b>\n" +
		"直接发送节点 URI 或 http(s):// 订阅链接（支持批量）\n\n" +
		"<b>📋 查看</b>\n" +
		"/menu - 交互式快捷菜单\n" +
		"/list - 选择节点列表 / 机场列表\n" +
		"/nodes - 手动节点列表\n" +
		"/subs - 远程订阅列表\n" +
		"/profiles - 订阅组列表与链接\n" +
		"/status - 系统状态与统计信息\n" +
		"/info [sub] &lt;序号&gt; - 查看节点/订阅详情\n" +
		"/search &lt;关键词&gt; - 搜索节点或订阅\n\n" +
		"<b>✏️ 编辑</b>\n" +
		"/enable [sub] &lt;序号|all&gt; - 启用\n" +
		"/disable [sub] &lt;序号|all&gt; - 禁用\n" +
		"/rename [sub] &lt;序号&gt; &lt;新名称&gt; - 重命名\n" +
		"/delete [sub] &lt;序号&gt; - 删除\n" +
		"/copy [sub] &lt;序号|all&gt; - 复制链接\n\n" +
		"<b>🔧 工具</b>\n" +
		"/import &lt;URL|Base64&gt; - 导入节点或订阅\n" +
		"/export [base64|raw] - 导出手动节点\n" +
		"/sort &lt;name|protocol|time|status&gt; - 排序节点\n" +
		"/dup [clean] - 检测或清理重复节点\n" +
		"/tags [node|sub] - 标签管理\n" +
		"/trename &lt;旧标签&gt; &lt;新标签&gt; - 重命名标签\n" +
		"/bind / /unbind - 绑定或解绑订阅组\n" +
		"/sub [订阅组名称或ID] - 获取订阅链接\n" +
		"/refresh - 刷新订阅缓存\n" +
		"/backup [webdav|r2] - 触发数据备份\n" +
		"/rotate - 轮换订阅 Token\n" +
		"/workers - 查看代理主机状态\n" +
		"/certs - 查看 TLS 证书有效期\n" +
		"/restart &lt;主机&gt; [xray|singbox] - 重启内核\n" +
		"/id - 查看用户与聊天 ID"
	kb := tgInlineKeyboard([][]tgInlineButton{
		{{Text: "📱 打开快捷菜单", CallbackData: "cmd_menu"}},
	})
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, msg, kb)
}

func (s *Service) tgRenderListTypeSelector(ctx context.Context, botToken, chatID string, messageID int64) {
	msg := "📋 <b>请选择列表类型</b>\n\n" +
		"🚀 节点列表：手动添加的代理节点\n" +
		"📡 机场列表：HTTP/HTTPS 机场订阅源\n\n" +
		"节点和机场订阅分开管理，避免序号混淆。"
	kb := tgInlineKeyboard([][]tgInlineButton{
		{
			{Text: "🚀 节点列表", CallbackData: "cmd_list_node"},
			{Text: "📡 机场列表", CallbackData: "cmd_list_sub"},
		},
		{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}},
	})
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, msg, kb)
}

func (s *Service) tgRenderStats(ctx context.Context, botToken, chatID string, messageID int64) {
	resources, _ := s.data.ListResources(ctx)
	profiles, _ := s.data.ListProfiles(ctx)

	subCnt, nodeCnt, enabledCnt := 0, 0, 0
	protoCounts := map[string]int{}
	for _, it := range resources {
		if repo.IsRemoteSubscriptionRecord(it) {
			subCnt++
		} else {
			nodeCnt++
			p := tgItemProtocol(it)
			protoCounts[p]++
		}
		if tgItemEnabled(it) {
			enabledCnt++
		}
	}
	disabledCnt := len(resources) - enabledCnt

	var b strings.Builder
	b.WriteString("📊 <b>MiHub 系统状态</b>\n\n")
	fmt.Fprintf(&b, "资源总数: <b>%d</b>\n", len(resources))
	fmt.Fprintf(&b, "├─ 远程订阅: <b>%d</b>\n", subCnt)
	fmt.Fprintf(&b, "├─ 手动节点: <b>%d</b>\n", nodeCnt)
	fmt.Fprintf(&b, "└─ 订阅组: <b>%d</b>\n\n", len(profiles))
	b.WriteString("状态:\n")
	fmt.Fprintf(&b, "✅ 已启用: <b>%d</b>\n", enabledCnt)
	fmt.Fprintf(&b, "⛔ 已禁用: <b>%d</b>\n", disabledCnt)

	if len(protoCounts) > 0 {
		type kv struct {
			k string
			v int
		}
		pairs := make([]kv, 0, len(protoCounts))
		for k, v := range protoCounts {
			pairs = append(pairs, kv{k, v})
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].v != pairs[j].v {
				return pairs[i].v > pairs[j].v
			}
			return pairs[i].k < pairs[j].k
		})
		b.WriteString("\n<b>节点协议分布：</b>\n")
		for _, p := range pairs {
			fmt.Fprintf(&b, "• %s: %d\n", html.EscapeString(p.k), p.v)
		}
	}

	kb := tgInlineKeyboard([][]tgInlineButton{
		{
			{Text: "🚀 节点列表", CallbackData: "cmd_list_node"},
			{Text: "📡 机场列表", CallbackData: "cmd_list_sub"},
		},
		{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}},
	})
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, b.String(), kb)
}

func (s *Service) tgRenderTagSelect(ctx context.Context, botToken, chatID string, messageID int64, itemType string) {
	all, _ := s.data.ListResources(ctx)
	items := tgFilterByType(all, itemType)

	tagCounts := map[string]int{}
	untagged := 0
	for _, it := range items {
		tags := tgItemTags(it)
		if len(tags) == 0 {
			untagged++
			continue
		}
		for _, t := range tags {
			tagCounts[t]++
		}
	}

	title := "🚀 选择节点标签"
	if itemType == "sub" {
		title = "📡 选择订阅标签"
	}
	text := fmt.Sprintf("<b>%s</b>\n\n共 %d 项", title, len(items))
	if len(tagCounts) > 0 {
		text += fmt.Sprintf("，%d 个标签", len(tagCounts))
	}

	type tagPair struct {
		name  string
		count int
	}
	pairs := make([]tagPair, 0, len(tagCounts))
	for name, count := range tagCounts {
		pairs = append(pairs, tagPair{name, count})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		return pairs[i].name < pairs[j].name
	})

	var rows [][]tgInlineButton
	for i := 0; i < len(pairs); i += 2 {
		var row []tgInlineButton
		for j := i; j < i+2 && j < len(pairs); j++ {
			p := pairs[j]
			row = append(row, tgInlineButton{
				Text:         fmt.Sprintf("%s (%d)", tgTruncateRunes(p.name, 16), p.count),
				CallbackData: fmt.Sprintf("tag_%s_%s", itemType, tgEncodeCallbackArg(p.name, 40)),
			})
		}
		rows = append(rows, row)
	}

	tail := []tgInlineButton{
		{Text: fmt.Sprintf("全部 (%d)", len(items)), CallbackData: fmt.Sprintf("tag_%s___all__", itemType)},
	}
	if untagged > 0 {
		tail = append(tail, tgInlineButton{
			Text:         fmt.Sprintf("无标签 (%d)", untagged),
			CallbackData: fmt.Sprintf("tag_%s___none__", itemType),
		})
	}
	rows = append(rows, tail)
	rows = append(rows, []tgInlineButton{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}})

	tgSendOrEdit(s, ctx, botToken, chatID, messageID, text, tgInlineKeyboard(rows))
}

func (s *Service) tgRenderList(ctx context.Context, botToken, chatID, userID string, messageID int64, itemType string, page int, tagFilter string, tgCfg map[string]any) {
	all, _ := s.data.ListResources(ctx)
	profiles, _ := s.data.ListProfiles(ctx)

	baseItems := tgFilterByType(all, itemType)
	// Keep original index within baseItems so item action callbacks match reliably.
	type indexedItem struct {
		origIdx int
		item    map[string]any
	}
	var filtered []indexedItem
	for idx, it := range baseItems {
		switch tagFilter {
		case "", "__all__":
			filtered = append(filtered, indexedItem{origIdx: idx, item: it})
		case "__none__":
			if len(tgItemTags(it)) == 0 {
				filtered = append(filtered, indexedItem{origIdx: idx, item: it})
			}
		default:
			if tgItemHasTag(it, tagFilter) {
				filtered = append(filtered, indexedItem{origIdx: idx, item: it})
			}
		}
	}

	title := "🚀 节点列表"
	if itemType == "sub" {
		title = "📡 机场列表"
	}
	if tagFilter == "__none__" {
		title += " · 无标签"
	} else if tagFilter != "" && tagFilter != "__all__" {
		title += " · " + tagFilter
	}

	if len(filtered) == 0 {
		emptyMsg := "📋 <b>暂无节点</b>\n\n直接发送 ss/vless/vmess/trojan 等链接即可添加节点"
		if itemType == "sub" {
			emptyMsg = "📋 <b>暂无机场订阅</b>\n\n直接发送 http(s):// 订阅链接即可添加机场订阅"
		}
		kb := tgInlineKeyboard([][]tgInlineButton{
			{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}},
		})
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, emptyMsg, kb)
		return
	}

	boundProfileID := tgGetBoundProfileID(tgCfg, userID)
	boundProfile := tgFindProfileByID(profiles, boundProfileID)
	boundField := "manualNodes"
	if itemType == "sub" {
		boundField = "subscriptions"
	}

	const pageSize = 6
	totalPages := (len(filtered) + pageSize - 1) / pageSize
	if page < 0 {
		page = 0
	}
	if page >= totalPages {
		page = totalPages - 1
	}
	startIdx := page * pageSize
	endIdx := startIdx + pageSize
	if endIdx > len(filtered) {
		endIdx = len(filtered)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "📋 <b>%s</b> (%d 个)\n第 %d/%d 页", html.EscapeString(title), len(filtered), page+1, totalPages)
	if boundProfile != nil {
		fmt.Fprintf(&b, " | 绑定: %s", html.EscapeString(httpx.StrVal(boundProfile, "name")))
	}
	b.WriteString("\n\n")

	var itemBtns []tgInlineButton
	for i := startIdx; i < endIdx; i++ {
		entry := filtered[i]
		it := entry.item
		name := httpx.StrVal(it, "name")
		if name == "" {
			name = "未命名"
		}
		statusIcon := "✅"
		if !tgItemEnabled(it) {
			statusIcon = "⛔"
		}
		linkIcon := ""
		if boundProfile != nil && tgProfileContainsID(boundProfile, boundField, httpx.StrVal(it, "id")) {
			linkIcon = "🔗"
		}
		typeIcon := "🚀 "
		extra := ""
		if repo.IsRemoteSubscriptionRecord(it) {
			typeIcon = "📡 "
			if cnt, ok := repo.ToInt64(it["nodeCount"]); ok && cnt > 0 {
				extra = fmt.Sprintf(" (%d)", cnt)
			}
		}
		fmt.Fprintf(&b, "<b>%d.</b> %s%s %s%s <code>%s</code>%s\n",
			i+1, statusIcon, linkIcon, typeIcon, html.EscapeString(name), html.EscapeString(tgItemProtocol(it)), extra)

		actionPrefix := "node_action_node_"
		if itemType == "sub" {
			actionPrefix = "node_action_sub_"
		}
		itemBtns = append(itemBtns, tgInlineButton{
			Text:         strconv.Itoa(i + 1),
			CallbackData: fmt.Sprintf("%s%d", actionPrefix, entry.origIdx),
		})
	}
	b.WriteString("\n点击序号查看详情和操作")

	pageSuffix := ""
	if tagFilter != "" && tagFilter != "__all__" {
		if tagFilter == "__none__" {
			pageSuffix = "___none__"
		} else {
			pageSuffix = "_" + tgEncodeCallbackArg(tagFilter, 36)
		}
	}

	var navBtns []tgInlineButton
	if page > 0 {
		navBtns = append(navBtns, tgInlineButton{
			Text:         "⬅️",
			CallbackData: fmt.Sprintf("list_page_%s_%d%s", itemType, page-1, pageSuffix),
		})
	}
	navBtns = append(navBtns, tgInlineButton{
		Text:         fmt.Sprintf("%d/%d", page+1, totalPages),
		CallbackData: "noop",
	})
	if page < totalPages-1 {
		navBtns = append(navBtns, tgInlineButton{
			Text:         "➡️",
			CallbackData: fmt.Sprintf("list_page_%s_%d%s", itemType, page+1, pageSuffix),
		})
	}

	backRow := []tgInlineButton{
		{Text: "🔙 返回标签", CallbackData: fmt.Sprintf("cmd_list_%s", itemType)},
		{Text: "🏠 菜单", CallbackData: "cmd_menu"},
	}

	tgSendOrEdit(s, ctx, botToken, chatID, messageID, b.String(), tgInlineKeyboard([][]tgInlineButton{
		itemBtns,
		navBtns,
		backRow,
	}))
}
