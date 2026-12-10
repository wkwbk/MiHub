package telegram

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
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

func (s *Service) tgRenderItemActions(ctx context.Context, botToken, chatID, userID string, messageID int64, itemType string, idx int, tgCfg map[string]any) {
	all, _ := s.data.ListResources(ctx)
	items := tgFilterByType(all, itemType)
	if idx < 0 || idx >= len(items) {
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, "⚠️ 对象不存在或已被删除", tgInlineKeyboard([][]tgInlineButton{
			{{Text: "🏠 返回菜单", CallbackData: "cmd_menu"}},
		}))
		return
	}

	it := items[idx]
	profiles, _ := s.data.ListProfiles(ctx)
	boundProfile := tgFindProfileByID(profiles, tgGetBoundProfileID(tgCfg, userID))
	boundField := "manualNodes"
	typeLabel := "节点"
	if itemType == "sub" {
		boundField = "subscriptions"
		typeLabel = "订阅"
	}
	enabled := tgItemEnabled(it)
	inProfile := boundProfile != nil && tgProfileContainsID(boundProfile, boundField, httpx.StrVal(it, "id"))

	name := httpx.StrVal(it, "name")
	if name == "" {
		name = "未命名"
	}
	statusText := "✅ 启用"
	if !enabled {
		statusText = "⛔ 禁用"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "📋 <b>%s #%d</b>\n\n", typeLabel, idx+1)
	fmt.Fprintf(&b, "名称: %s\n", html.EscapeString(name))
	fmt.Fprintf(&b, "协议: <code>%s</code>\n", html.EscapeString(tgItemProtocol(it)))
	fmt.Fprintf(&b, "状态: %s\n", statusText)
	if itemType == "sub" {
		if cnt, ok := repo.ToInt64(it["nodeCount"]); ok && cnt > 0 {
			fmt.Fprintf(&b, "节点数: <b>%d</b>\n", cnt)
		}
		if ui, ok := it["userInfo"].(map[string]any); ok && len(ui) > 0 {
			upload, _ := repo.ToInt64(ui["upload"])
			download, _ := repo.ToInt64(ui["download"])
			total, _ := repo.ToInt64(ui["total"])
			if total > 0 {
				used := upload + download
				pct := float64(used) * 100.0 / float64(total)
				fmt.Fprintf(&b, "流量: <code>%s / %s (%.1f%%)</code>\n", tgFormatBytes(used), tgFormatBytes(total), pct)
			}
			if expSec, _ := repo.ToInt64(ui["expire"]); expSec > 0 {
				cst := time.FixedZone("UTC+8", 8*3600)
				expStr := time.Unix(expSec, 0).In(cst).Format("2006-01-02")
				remDays := int(time.Until(time.Unix(expSec, 0)).Hours() / 24)
				if remDays >= 0 {
					fmt.Fprintf(&b, "到期: <code>%s</code>（剩余 %d 天）\n", expStr, remDays)
				} else {
					fmt.Fprintf(&b, "到期: <code>%s</code>（已过期）\n", expStr)
				}
			}
		}
	}
	if tags := tgItemTags(it); len(tags) > 0 {
		fmt.Fprintf(&b, "标签: %s\n", html.EscapeString(strings.Join(tags, ", ")))
	}
	if boundProfile != nil {
		if inProfile {
			fmt.Fprintf(&b, "订阅组 (%s): 🔗 已关联\n", html.EscapeString(httpx.StrVal(boundProfile, "name")))
		} else {
			fmt.Fprintf(&b, "订阅组 (%s): 未关联\n", html.EscapeString(httpx.StrVal(boundProfile, "name")))
		}
	}

	toggleText := "⛔ 禁用"
	if !enabled {
		toggleText = "✅ 启用"
	}
	rows := [][]tgInlineButton{
		{
			{Text: toggleText, CallbackData: fmt.Sprintf("toggle_%s_%d", itemType, idx)},
			{Text: "📋 复制", CallbackData: fmt.Sprintf("copy_%s_%d", itemType, idx)},
		},
	}
	if boundProfile != nil {
		if inProfile {
			rows = append(rows, []tgInlineButton{{Text: "➖ 从订阅组移除", CallbackData: fmt.Sprintf("unlink_%s_%d", itemType, idx)}})
		} else {
			rows = append(rows, []tgInlineButton{{Text: "➕ 添加到订阅组", CallbackData: fmt.Sprintf("link_%s_%d", itemType, idx)}})
		}
	}
	rows = append(rows, []tgInlineButton{
		{Text: "✏️ 重命名", CallbackData: fmt.Sprintf("prompt_rename_%s_%d", itemType, idx)},
		{Text: "🗑️ 删除", CallbackData: fmt.Sprintf("confirm_delete_%s_%d", itemType, idx)},
	})
	rows = append(rows, []tgInlineButton{
		{Text: "◀️ 返回列表", CallbackData: fmt.Sprintf("tag_%s___all__", itemType)},
		{Text: "🏠 菜单", CallbackData: "cmd_menu"},
	})

	tgSendOrEdit(s, ctx, botToken, chatID, messageID, b.String(), tgInlineKeyboard(rows))
}

func (s *Service) tgRenderTagManage(ctx context.Context, botToken, chatID string, messageID int64, itemType string) {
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

	typeLabel := "节点"
	switchBtn := tgInlineButton{Text: "📡 切换至订阅标签", CallbackData: "tmls_sub"}
	if itemType == "sub" {
		typeLabel = "订阅"
		switchBtn = tgInlineButton{Text: "🚀 切换至节点标签", CallbackData: "tmls_node"}
	}

	text := fmt.Sprintf("🏷️ <b>标签管理（%s）</b>\n\n共 %d 项，%d 个标签", typeLabel, len(items), len(tagCounts))
	if untagged > 0 {
		text += fmt.Sprintf("，%d 项无标签", untagged)
	}
	if len(tagCounts) > 0 {
		text += "\n\n点击标签可执行查看、重命名或删除："
	} else {
		text += "\n\n当前暂无标签。"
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
	for _, p := range pairs {
		rows = append(rows, []tgInlineButton{{
			Text:         fmt.Sprintf("🏷️ %s (%d)", tgTruncateRunes(p.name, 16), p.count),
			CallbackData: fmt.Sprintf("tmgr_%s_%s", itemType, tgEncodeCallbackArg(p.name, 40)),
		}})
	}
	rows = append(rows, []tgInlineButton{switchBtn})
	rows = append(rows, []tgInlineButton{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}})

	tgSendOrEdit(s, ctx, botToken, chatID, messageID, text, tgInlineKeyboard(rows))
}

func (s *Service) tgRenderTagActions(ctx context.Context, botToken, chatID string, messageID int64, itemType, tagName string) {
	all, _ := s.data.ListResources(ctx)
	items := tgFilterByType(all, itemType)
	count := 0
	for _, it := range items {
		if tgItemHasTag(it, tagName) {
			count++
		}
	}
	enc := tgEncodeCallbackArg(tagName, 40)
	text := fmt.Sprintf("🏷️ <b>%s</b>\n\n关联 %d 项\n\n选择要执行的操作：", html.EscapeString(tagName), count)
	kb := tgInlineKeyboard([][]tgInlineButton{
		{
			{Text: "✏️ 重命名", CallbackData: fmt.Sprintf("tmrn_%s_%s", itemType, enc)},
			{Text: "📋 查看列表", CallbackData: fmt.Sprintf("tag_%s_%s", itemType, enc)},
		},
		{
			{Text: "🗑️ 删除关联项", CallbackData: fmt.Sprintf("tmrm_%s_%s", itemType, enc)},
			{Text: "🚫 移除该标签", CallbackData: fmt.Sprintf("tmcl_%s_%s", itemType, enc)},
		},
		{{Text: "🔙 返回", CallbackData: fmt.Sprintf("tmls_%s", itemType)}},
	})
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, text, kb)
}

func (s *Service) tgApplyTagOperation(ctx context.Context, itemType, tagName, op, newName string) int {
	all, _ := s.data.ListResources(ctx)
	items := tgFilterByType(all, itemType)

	if op == "delete" {
		var ids []string
		for _, it := range items {
			if tgItemHasTag(it, tagName) {
				if id := httpx.StrVal(it, "id"); id != "" {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			return 0
		}
		if err := s.data.DeleteResourcesByIDs(ctx, ids); err != nil {
			return 0
		}
		if itemType == "sub" {
			_, _ = s.data.PruneSubscriptionRefsFromProfiles(ctx, ids)
		} else {
			_, _ = s.data.PruneManualNodeRefsFromProfiles(ctx, ids)
		}
		repo.InvalidateNodeCaches(ctx, s.cache, s.data)
		return len(ids)
	}

	var changed []map[string]any
	trimmedNew := strings.TrimSpace(newName)
	for _, it := range items {
		tags := tgItemTags(it)
		if !tgItemHasTag(it, tagName) {
			continue
		}
		var nextTags []string
		seen := map[string]struct{}{}
		for _, t := range tags {
			if t == tagName {
				if op == "rename" && trimmedNew != "" {
					if _, dup := seen[trimmedNew]; !dup {
						nextTags = append(nextTags, trimmedNew)
						seen[trimmedNew] = struct{}{}
					}
				}
				continue
			}
			if _, dup := seen[t]; !dup {
				nextTags = append(nextTags, t)
				seen[t] = struct{}{}
			}
		}
		it["tags"] = nextTags
		changed = append(changed, it)
	}
	if len(changed) == 0 {
		return 0
	}
	if err := s.data.PutManyResources(ctx, changed); err != nil {
		return 0
	}
	repo.InvalidateNodeCaches(ctx, s.cache, s.data)
	return len(changed)
}

func (s *Service) tgRenderBindPanel(ctx context.Context, botToken, chatID, userID string, messageID int64, tgCfg map[string]any) {
	profiles, _ := s.data.ListProfiles(ctx)
	boundID := tgGetBoundProfileID(tgCfg, userID)

	if len(profiles) == 0 {
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, "🔗 <b>绑定订阅组</b>\n\n暂无订阅组，请先在 Web 面板创建订阅组。", tgInlineKeyboard([][]tgInlineButton{
			{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}},
		}))
		return
	}

	var b strings.Builder
	b.WriteString("🔗 <b>绑定订阅组</b>\n\n")
	if bp := tgFindProfileByID(profiles, boundID); bp != nil {
		fmt.Fprintf(&b, "当前绑定: <b>%s</b>\n", html.EscapeString(httpx.StrVal(bp, "name")))
	} else {
		b.WriteString("当前未绑定订阅组\n")
	}
	b.WriteString("绑定后，通过 Bot 推送的新节点/订阅将自动关联到该订阅组。\n\n请选择要绑定的订阅组：")

	var rows [][]tgInlineButton
	for _, p := range profiles {
		pid := httpx.StrVal(p, "id")
		pname := httpx.StrVal(p, "name")
		if pname == "" {
			pname = pid
		}
		label := "📁 " + tgTruncateRunes(pname, 20)
		if pid == boundID {
			label = "✅ " + tgTruncateRunes(pname, 20)
		}
		rows = append(rows, []tgInlineButton{{
			Text:         label,
			CallbackData: "bind_profile_" + pid,
		}})
	}
	if boundID != "" {
		rows = append(rows, []tgInlineButton{{Text: "🔓 解除绑定", CallbackData: "unbind_profile"}})
	}
	rows = append(rows, []tgInlineButton{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}})

	tgSendOrEdit(s, ctx, botToken, chatID, messageID, b.String(), tgInlineKeyboard(rows))
}

func (s *Service) tgRenderProfiles(r *http.Request, botToken, chatID string, messageID int64, settingsMain map[string]any, page int) {
	ctx := r.Context()
	origin := strings.TrimRight(auth.ResolvePublicOrRequestOrigin(r, s.publicURL), "/")
	subPath := httpx.TrimmedStr(settingsMain, "profileToken")
	if subPath == "" {
		subPath = "sub"
	}
	profiles, _ := s.data.ListProfiles(ctx)
	if len(profiles) == 0 {
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, "📁 <b>订阅组列表</b>\n\n暂无订阅组，请先在 Web 面板创建。", tgInlineKeyboard([][]tgInlineButton{
			{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}},
		}))
		return
	}

	const pageSize = 10
	totalPages := (len(profiles) + pageSize - 1) / pageSize
	if page < 0 {
		page = 0
	}
	if page >= totalPages {
		page = totalPages - 1
	}
	startIdx := page * pageSize
	endIdx := startIdx + pageSize
	if endIdx > len(profiles) {
		endIdx = len(profiles)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "📁 <b>订阅组列表</b> (%d 个)", len(profiles))
	if totalPages > 1 {
		fmt.Fprintf(&b, " · 第 %d/%d 页", page+1, totalPages)
	}
	b.WriteString("\n\n")

	for i := startIdx; i < endIdx; i++ {
		p := profiles[i]
		name := httpx.TrimmedStr(p, "name")
		if name == "" {
			name = tgProfilePublicID(p)
		}
		prefix := "• "
		if !tgItemEnabled(p) {
			prefix = "• ⛔ "
		}
		subURL := tgProfileSubURL(origin, subPath, p)
		shortLink := httpx.TrimmedStr(p, "shortLink")
		fmt.Fprintf(&b, "%s<b>%s</b>\n", prefix, html.EscapeString(name))
		if subURL != "" {
			fmt.Fprintf(&b, "🔗 <code>%s</code>\n", html.EscapeString(subURL))
		}
		if shortLink != "" {
			fmt.Fprintf(&b, "📎 短链: <code>%s</code>\n", html.EscapeString(shortLink))
		}
		if i < endIdx-1 {
			b.WriteString("\n")
		}
	}

	var rows [][]tgInlineButton
	if totalPages > 1 {
		var nav []tgInlineButton
		if page > 0 {
			nav = append(nav, tgInlineButton{Text: "⬅️", CallbackData: fmt.Sprintf("profiles_page_%d", page-1)})
		}
		nav = append(nav, tgInlineButton{Text: fmt.Sprintf("%d/%d", page+1, totalPages), CallbackData: "noop"})
		if page < totalPages-1 {
			nav = append(nav, tgInlineButton{Text: "➡️", CallbackData: fmt.Sprintf("profiles_page_%d", page+1)})
		}
		rows = append(rows, nav)
	}
	rows = append(rows, []tgInlineButton{
		{Text: "🔗 绑定订阅组", CallbackData: "cmd_bind"},
		{Text: "🏠 菜单", CallbackData: "cmd_menu"},
	})
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, b.String(), tgInlineKeyboard(rows))
}

func tgFormatBytes(b int64) string {
	if b < 0 {
		b = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
		tb = 1024 * gb
	)
	switch {
	case b >= tb:
		return fmt.Sprintf("%.2f TB", float64(b)/float64(tb))
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func (s *Service) tgRenderSubLinks(r *http.Request, botToken, chatID string, messageID int64, settingsMain map[string]any) {
	s.tgRenderSubLinksPage(r, botToken, chatID, messageID, settingsMain, 0)
}

func (s *Service) tgRenderSubLinksPage(r *http.Request, botToken, chatID string, messageID int64, settingsMain map[string]any, page int) {
	ctx := r.Context()
	origin := strings.TrimRight(auth.ResolvePublicOrRequestOrigin(r, s.publicURL), "/")
	tok := httpx.TrimmedStr(settingsMain, "myToken")
	subPath := httpx.TrimmedStr(settingsMain, "profileToken")
	if subPath == "" {
		subPath = "sub"
	}
	profiles, _ := s.data.ListProfiles(ctx)

	const pageSize = 10
	totalPages := 1
	if len(profiles) > 0 {
		totalPages = (len(profiles) + pageSize - 1) / pageSize
	}
	if page < 0 {
		page = 0
	}
	if page >= totalPages {
		page = totalPages - 1
	}

	var b strings.Builder
	b.WriteString("🔗 <b>订阅链接</b>")
	if totalPages > 1 {
		fmt.Fprintf(&b, " · 第 %d/%d 页", page+1, totalPages)
	}
	b.WriteString("\n\n")
	if page == 0 && tok != "" {
		fmt.Fprintf(&b, "<b>主订阅:</b>\n<code>%s/%s</code>\n\n", html.EscapeString(origin), html.EscapeString(tok))
	}
	if len(profiles) > 0 {
		startIdx := page * pageSize
		endIdx := startIdx + pageSize
		if endIdx > len(profiles) {
			endIdx = len(profiles)
		}
		fmt.Fprintf(&b, "<b>订阅组 (%d):</b>\n", len(profiles))
		for i := startIdx; i < endIdx; i++ {
			p := profiles[i]
			name := httpx.TrimmedStr(p, "name")
			if name == "" {
				name = tgProfilePublicID(p)
			}
			prefix := "• "
			if !tgItemEnabled(p) {
				prefix = "• ⛔ "
			}
			subURL := tgProfileSubURL(origin, subPath, p)
			shortLink := httpx.TrimmedStr(p, "shortLink")
			fmt.Fprintf(&b, "%s<b>%s</b>\n", prefix, html.EscapeString(name))
			if subURL != "" {
				fmt.Fprintf(&b, "<code>%s</code>\n", html.EscapeString(subURL))
			}
			if shortLink != "" {
				fmt.Fprintf(&b, "📎 短链: <code>%s</code>\n", html.EscapeString(shortLink))
			}
		}
	} else if tok == "" {
		b.WriteString("⚠️ 暂未配置主订阅 Token 或订阅组。")
	}

	var rows [][]tgInlineButton
	if totalPages > 1 {
		var nav []tgInlineButton
		if page > 0 {
			nav = append(nav, tgInlineButton{Text: "⬅️", CallbackData: fmt.Sprintf("sublinks_page_%d", page-1)})
		}
		nav = append(nav, tgInlineButton{Text: fmt.Sprintf("%d/%d", page+1, totalPages), CallbackData: "noop"})
		if page < totalPages-1 {
			nav = append(nav, tgInlineButton{Text: "➡️", CallbackData: fmt.Sprintf("sublinks_page_%d", page+1)})
		}
		rows = append(rows, nav)
	}
	rows = append(rows, []tgInlineButton{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}})
	tgSendOrEdit(s, ctx, botToken, chatID, messageID, b.String(), tgInlineKeyboard(rows))
}

func (s *Service) tgSetAllEnabled(ctx context.Context, enabled bool) int {
	all, _ := s.data.ListResources(ctx)
	var changed []map[string]any
	for _, it := range all {
		if tgItemEnabled(it) != enabled {
			it["enabled"] = enabled
			changed = append(changed, it)
		}
	}
	if len(changed) == 0 {
		return 0
	}
	if err := s.data.PutManyResources(ctx, changed); err != nil {
		return 0
	}
	repo.InvalidateNodeCaches(ctx, s.cache, s.data)
	return len(changed)
}

func (s *Service) tgDeleteAllResources(ctx context.Context) int {
	all, _ := s.data.ListResources(ctx)
	var subIDs, nodeIDs, allIDs []string
	for _, it := range all {
		id := httpx.StrVal(it, "id")
		if id == "" {
			continue
		}
		allIDs = append(allIDs, id)
		if repo.IsRemoteSubscriptionRecord(it) {
			subIDs = append(subIDs, id)
		} else {
			nodeIDs = append(nodeIDs, id)
		}
	}
	if len(allIDs) == 0 {
		return 0
	}
	if err := s.data.DeleteResourcesByIDs(ctx, allIDs); err != nil {
		return 0
	}
	if len(subIDs) > 0 {
		_, _ = s.data.PruneSubscriptionRefsFromProfiles(ctx, subIDs)
	}
	if len(nodeIDs) > 0 {
		_, _ = s.data.PruneManualNodeRefsFromProfiles(ctx, nodeIDs)
	}
	repo.InvalidateNodeCaches(ctx, s.cache, s.data)
	return len(allIDs)
}

func (s *Service) tgAutoLinkToBoundProfile(ctx context.Context, userID string, tgCfg map[string]any, field string, newIDs []string) {
	if len(newIDs) == 0 {
		return
	}
	boundID := tgGetBoundProfileID(tgCfg, userID)
	if boundID == "" {
		return
	}
	profiles, _ := s.data.ListProfiles(ctx)
	profile := tgFindProfileByID(profiles, boundID)
	if profile == nil {
		return
	}
	existing := httpx.ToStringSlice(profile[field])
	seen := map[string]struct{}{}
	for _, id := range existing {
		seen[id] = struct{}{}
	}
	added := false
	for _, id := range newIDs {
		if _, ok := seen[id]; !ok {
			existing = append(existing, id)
			seen[id] = struct{}{}
			added = true
		}
	}
	if !added {
		return
	}
	profile[field] = existing
	_ = s.data.PutProfile(ctx, profile)
}

func parsePositiveIndex(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid positive index")
	}
	return n, nil
}

func tgParseTypeAndTail(rest string) (string, string) {
	sep := strings.Index(rest, "_")
	if sep < 0 {
		return rest, ""
	}
	return rest[:sep], rest[sep+1:]
}

func (s *Service) handleTelegramCallbackQuery(r *http.Request, cbID, chatID, userID string, messageID int64, data, botToken string, settingsMain, tgCfg map[string]any) {
	ctx := r.Context()

	if data == "noop" {
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		return
	}

	// Tag management panels
	if strings.HasPrefix(data, "tmls_") {
		itemType := strings.TrimPrefix(data, "tmls_")
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderTagManage(ctx, botToken, chatID, messageID, itemType)
		return
	}
	if strings.HasPrefix(data, "tmgr_") {
		itemType, raw := tgParseTypeAndTail(strings.TrimPrefix(data, "tmgr_"))
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderTagActions(ctx, botToken, chatID, messageID, itemType, tgDecodeCallbackArg(raw))
		return
	}
	if strings.HasPrefix(data, "tmrn_") {
		itemType, raw := tgParseTypeAndTail(strings.TrimPrefix(data, "tmrn_"))
		tagName := tgDecodeCallbackArg(raw)
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		msg := fmt.Sprintf("✏️ <b>重命名标签</b>\n\n当前名称：<code>%s</code>\n\n请发送命令完成重命名：\n<code>/trename %s 新名称</code>",
			html.EscapeString(tagName), html.EscapeString(tagName))
		kb := tgInlineKeyboard([][]tgInlineButton{
			{{Text: "🔙 返回", CallbackData: fmt.Sprintf("tmgr_%s_%s", itemType, tgEncodeCallbackArg(tagName, 40))}},
		})
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, msg, kb)
		return
	}
	if strings.HasPrefix(data, "tmcl_") {
		itemType, raw := tgParseTypeAndTail(strings.TrimPrefix(data, "tmcl_"))
		n := s.tgApplyTagOperation(ctx, itemType, tgDecodeCallbackArg(raw), "clear", "")
		s.answerTelegramCallback(ctx, botToken, cbID, fmt.Sprintf("已移除 %d 项的标签", n), false)
		s.tgRenderTagManage(ctx, botToken, chatID, messageID, itemType)
		return
	}
	if strings.HasPrefix(data, "tmrm_") {
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行删除操作", true)
			return
		}
		itemType, raw := tgParseTypeAndTail(strings.TrimPrefix(data, "tmrm_"))
		n := s.tgApplyTagOperation(ctx, itemType, tgDecodeCallbackArg(raw), "delete", "")
		s.answerTelegramCallback(ctx, botToken, cbID, fmt.Sprintf("已删除 %d 项关联条目", n), false)
		s.tgRenderTagManage(ctx, botToken, chatID, messageID, itemType)
		return
	}

	// Tag filter -> list
	if strings.HasPrefix(data, "tag_") {
		itemType, raw := tgParseTypeAndTail(strings.TrimPrefix(data, "tag_"))
		tagFilter := raw
		if raw != "__all__" && raw != "__none__" {
			tagFilter = tgDecodeCallbackArg(raw)
		}
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderList(ctx, botToken, chatID, userID, messageID, itemType, 0, tagFilter, tgCfg)
		return
	}

	// Pagination
	if strings.HasPrefix(data, "list_page_") {
		itemType, rest := tgParseTypeAndTail(strings.TrimPrefix(data, "list_page_"))
		pageStr, rawTag := tgParseTypeAndTail(rest)
		page, _ := strconv.Atoi(pageStr)
		tagFilter := ""
		if rawTag == "__none__" {
			tagFilter = "__none__"
		} else if rawTag != "" && rawTag != "__all__" {
			tagFilter = tgDecodeCallbackArg(rawTag)
		}
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderList(ctx, botToken, chatID, userID, messageID, itemType, page, tagFilter, tgCfg)
		return
	}
	if strings.HasPrefix(data, "profiles_page_") {
		page, _ := strconv.Atoi(strings.TrimPrefix(data, "profiles_page_"))
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderProfiles(r, botToken, chatID, messageID, settingsMain, page)
		return
	}
	if strings.HasPrefix(data, "sublinks_page_") {
		page, _ := strconv.Atoi(strings.TrimPrefix(data, "sublinks_page_"))
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderSubLinksPage(r, botToken, chatID, messageID, settingsMain, page)
		return
	}

	// Item action panel
	if strings.HasPrefix(data, "node_action_") {
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, "node_action_"))
		idx, err := strconv.Atoi(idxStr)
		if err != nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "参数无效", true)
			return
		}
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderItemActions(ctx, botToken, chatID, userID, messageID, itemType, idx, tgCfg)
		return
	}

	// Toggle single item
	if strings.HasPrefix(data, "toggle_") {
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, "toggle_"))
		idx, err := strconv.Atoi(idxStr)
		all, _ := s.data.ListResources(ctx)
		items := tgFilterByType(all, itemType)
		if err != nil || idx < 0 || idx >= len(items) {
			s.answerTelegramCallback(ctx, botToken, cbID, "对象不存在", true)
			return
		}
		it := items[idx]
		nextEnabled := !tgItemEnabled(it)
		it["enabled"] = nextEnabled
		_ = s.data.PutResource(ctx, it)
		repo.InvalidateNodeCaches(ctx, s.cache, s.data)
		toast := "已启用"
		if !nextEnabled {
			toast = "已禁用"
		}
		s.answerTelegramCallback(ctx, botToken, cbID, toast, false)
		s.tgRenderItemActions(ctx, botToken, chatID, userID, messageID, itemType, idx, tgCfg)
		return
	}

	// Copy single item URL
	if strings.HasPrefix(data, "copy_") {
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, "copy_"))
		idx, err := strconv.Atoi(idxStr)
		all, _ := s.data.ListResources(ctx)
		items := tgFilterByType(all, itemType)
		if err != nil || idx < 0 || idx >= len(items) {
			s.answerTelegramCallback(ctx, botToken, cbID, "对象不存在", true)
			return
		}
		s.answerTelegramCallback(ctx, botToken, cbID, "已发送", false)
		label := "节点链接"
		if itemType == "sub" {
			label = "订阅链接"
		}
		_ = s.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("📋 <b>%s</b>\n\n<code>%s</code>", label, html.EscapeString(httpx.StrVal(items[idx], "url"))))
		return
	}

	// Link / unlink item to bound profile
	if strings.HasPrefix(data, "link_") || strings.HasPrefix(data, "unlink_") {
		isUnlink := strings.HasPrefix(data, "unlink_")
		prefix := "link_"
		if isUnlink {
			prefix = "unlink_"
		}
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, prefix))
		idx, err := strconv.Atoi(idxStr)
		all, _ := s.data.ListResources(ctx)
		items := tgFilterByType(all, itemType)
		profiles, _ := s.data.ListProfiles(ctx)
		profile := tgFindProfileByID(profiles, tgGetBoundProfileID(tgCfg, userID))
		if err != nil || idx < 0 || idx >= len(items) || profile == nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "操作失败", true)
			return
		}
		field := "manualNodes"
		if itemType == "sub" {
			field = "subscriptions"
		}
		itemID := httpx.StrVal(items[idx], "id")
		cur := httpx.ToStringSlice(profile[field])
		if isUnlink {
			next := make([]string, 0, len(cur))
			for _, id := range cur {
				if id != itemID {
					next = append(next, id)
				}
			}
			profile[field] = next
			_ = s.data.PutProfile(ctx, profile)
			s.answerTelegramCallback(ctx, botToken, cbID, "已从 "+httpx.StrVal(profile, "name")+" 移除", false)
		} else {
			if !tgProfileContainsID(profile, field, itemID) {
				cur = append(cur, itemID)
				profile[field] = cur
				_ = s.data.PutProfile(ctx, profile)
			}
			s.answerTelegramCallback(ctx, botToken, cbID, "已添加到 "+httpx.StrVal(profile, "name"), false)
		}
		s.tgRenderItemActions(ctx, botToken, chatID, userID, messageID, itemType, idx, tgCfg)
		return
	}

	// Rename prompt
	if strings.HasPrefix(data, "prompt_rename_") {
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, "prompt_rename_"))
		idx, _ := strconv.Atoi(idxStr)
		s.answerTelegramCallback(ctx, botToken, cbID, "请发送重命名命令", false)
		if itemType == "sub" {
			_ = s.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("✏️ 请回复以下格式重命名订阅：\n<code>/rename sub %d 新名称</code>", idx+1))
		} else {
			_ = s.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("✏️ 请回复以下格式重命名节点：\n<code>/rename %d 新名称</code>", idx+1))
		}
		return
	}

	// Confirm / execute single item delete
	if strings.HasPrefix(data, "confirm_delete_") && data != "confirm_delete_all" {
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, "confirm_delete_"))
		idx, _ := strconv.Atoi(idxStr)
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		kb := tgInlineKeyboard([][]tgInlineButton{
			{
				{Text: "⚠️ 确认删除", CallbackData: fmt.Sprintf("do_delete_%s_%d", itemType, idx)},
				{Text: "❌ 取消", CallbackData: fmt.Sprintf("node_action_%s_%d", itemType, idx)},
			},
		})
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, "⚠️ <b>确认删除此对象吗？</b>\n此操作无法撤销。", kb)
		return
	}
	if strings.HasPrefix(data, "do_delete_") && data != "do_delete_all" {
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行删除操作", true)
			return
		}
		itemType, idxStr := tgParseTypeAndTail(strings.TrimPrefix(data, "do_delete_"))
		idx, err := strconv.Atoi(idxStr)
		all, _ := s.data.ListResources(ctx)
		items := tgFilterByType(all, itemType)
		if err != nil || idx < 0 || idx >= len(items) {
			s.answerTelegramCallback(ctx, botToken, cbID, "对象不存在", true)
			return
		}
		itemID := httpx.StrVal(items[idx], "id")
		_ = s.data.DeleteResourcesByIDs(ctx, []string{itemID})
		if itemType == "sub" {
			_, _ = s.data.PruneSubscriptionRefsFromProfiles(ctx, []string{itemID})
		} else {
			_, _ = s.data.PruneManualNodeRefsFromProfiles(ctx, []string{itemID})
		}
		repo.InvalidateNodeCaches(ctx, s.cache, s.data)
		s.answerTelegramCallback(ctx, botToken, cbID, "已删除", false)
		s.tgRenderList(ctx, botToken, chatID, userID, messageID, itemType, 0, "", tgCfg)
		return
	}

	// Bind / unbind profile
	if strings.HasPrefix(data, "bind_profile_") {
		pid := strings.TrimPrefix(data, "bind_profile_")
		profiles, _ := s.data.ListProfiles(ctx)
		profile := tgFindProfileByID(profiles, pid)
		if profile == nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "订阅组不存在", true)
			return
		}
		tgSetBoundProfileID(settingsMain, tgCfg, userID, pid)
		_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain)
		s.answerTelegramCallback(ctx, botToken, cbID, "已绑定: "+httpx.StrVal(profile, "name"), false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID,
			fmt.Sprintf("✅ <b>绑定成功</b>\n\n已绑定到: <b>%s</b>", html.EscapeString(httpx.StrVal(profile, "name"))),
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
		return
	}
	if data == "unbind_profile" {
		tgSetBoundProfileID(settingsMain, tgCfg, userID, "")
		_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain)
		s.answerTelegramCallback(ctx, botToken, cbID, "已解除绑定", false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, "✅ 已解除绑定",
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
		return
	}

	// Static menu buttons
	switch data {
	case "cmd_menu":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderMenu(ctx, botToken, chatID, messageID)
	case "cmd_list_node":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderTagSelect(ctx, botToken, chatID, messageID, "node")
	case "cmd_list_sub":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderTagSelect(ctx, botToken, chatID, messageID, "sub")
	case "cmd_stats":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderStats(ctx, botToken, chatID, messageID)
	case "cmd_bind":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderBindPanel(ctx, botToken, chatID, userID, messageID, tgCfg)
	case "cmd_profiles":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderProfiles(r, botToken, chatID, messageID, settingsMain, 0)
	case "cmd_sub":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderSubLinks(r, botToken, chatID, messageID, settingsMain)
	case "cmd_refresh":
		s.answerTelegramCallback(ctx, botToken, cbID, "正在刷新订阅...", false)
		s.dispatchTelegramText(r, chatID, userID, "/refresh", botToken, settingsMain, tgCfg)
	case "cmd_backup":
		s.answerTelegramCallback(ctx, botToken, cbID, "正在执行备份...", false)
		s.dispatchTelegramText(r, chatID, userID, "/backup", botToken, settingsMain, tgCfg)
	case "cmd_help":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.tgRenderHelp(ctx, botToken, chatID, messageID)
	case "cmd_dup_clean":
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行清理", true)
			return
		}
		n := s.tgCleanDuplicates(ctx)
		s.answerTelegramCallback(ctx, botToken, cbID, fmt.Sprintf("已清理 %d 个重复节点", n), false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID,
			fmt.Sprintf("🧹 已清理 <b>%d</b> 个重复手动节点", n),
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
	case "prompt_search":
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		_ = s.sendTelegramHTML(ctx, botToken, chatID, "🔍 <b>搜索节点或订阅</b>\n\n请发送：<code>/search 关键词</code>\n例：<code>/search 香港</code>")
	case "cmd_enable_all":
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行全量启停", true)
			return
		}
		n := s.tgSetAllEnabled(ctx, true)
		s.answerTelegramCallback(ctx, botToken, cbID, fmt.Sprintf("已启用 %d 项", n), false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID,
			fmt.Sprintf("✅ 已全部启用（本次变更 <b>%d</b> 项）", n),
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
	case "cmd_disable_all":
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行全量启停", true)
			return
		}
		n := s.tgSetAllEnabled(ctx, false)
		s.answerTelegramCallback(ctx, botToken, cbID, fmt.Sprintf("已禁用 %d 项", n), false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID,
			fmt.Sprintf("⛔ 已全部禁用（本次变更 <b>%d</b> 项）", n),
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
	case "confirm_delete_all":
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行清空操作", true)
			return
		}
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		kb := tgInlineKeyboard([][]tgInlineButton{
			{
				{Text: "⚠️ 确认清空全部", CallbackData: "do_delete_all"},
				{Text: "❌ 取消", CallbackData: "cmd_menu"},
			},
		})
		tgSendOrEdit(s, ctx, botToken, chatID, messageID, "⚠️ <b>确认清空全部节点和订阅？</b>\n此操作无法撤销。", kb)
	case "do_delete_all":
		if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
			s.answerTelegramCallback(ctx, botToken, cbID, "仅管理员可执行清空操作", true)
			return
		}
		n := s.tgDeleteAllResources(ctx)
		s.answerTelegramCallback(ctx, botToken, cbID, fmt.Sprintf("已清空 %d 项", n), false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID,
			fmt.Sprintf("🗑️ 已清空全部资源（共删除 <b>%d</b> 项）", n),
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
	case "cancel_action":
		s.answerTelegramCallback(ctx, botToken, cbID, "已取消", false)
		s.tgRenderMenu(ctx, botToken, chatID, messageID)
	default:
		// Fallback: treat legacy callback_data as slash command
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		s.dispatchTelegramText(r, chatID, userID, "/"+strings.TrimPrefix(data, "/"), botToken, settingsMain, tgCfg)
	}
}
