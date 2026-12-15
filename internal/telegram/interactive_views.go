package telegram

import (
	"cmp"
	"context"
	"fmt"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
	"html"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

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
	slices.SortFunc(pairs, func(a, b tagPair) int {
		if c := cmp.Compare(b.count, a.count); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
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
	memberCounts, _ := s.data.CountProfileMembersByProfile(ctx)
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
		var badges []string
		if sh, ok := p["selfHostedSource"].(map[string]any); ok && httpx.ToBoolFlag(sh["enabled"]) {
			badges = append(badges, "🖥️ 自建源")
		}
		if mc := memberCounts[httpx.TrimmedStr(p, "id")]; mc > 0 {
			badges = append(badges, fmt.Sprintf("👥 %d 成员", mc))
		}
		subURL := tgProfileSubURL(origin, subPath, p)
		shortLink := httpx.TrimmedStr(p, "shortLink")
		if len(badges) > 0 {
			fmt.Fprintf(&b, "%s<b>%s</b> (%s)\n", prefix, html.EscapeString(name), strings.Join(badges, " · "))
		} else {
			fmt.Fprintf(&b, "%s<b>%s</b>\n", prefix, html.EscapeString(name))
		}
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
