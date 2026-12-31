package telegram

import (
	"fmt"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
	"html"
	"net/http"
	"strconv"
	"strings"
)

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
		if itemType == "sub" {
			_ = s.data.PutSubscription(ctx, it)
		} else {
			_ = s.data.PutManualNode(ctx, it)
		}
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
		_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("📋 <b>%s</b>\n\n<code>%s</code>", label, html.EscapeString(httpx.StrVal(items[idx], "url"))))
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
			repo.InvalidateNodeCaches(ctx, s.cache, s.data)
			s.answerTelegramCallback(ctx, botToken, cbID, "已从 "+httpx.StrVal(profile, "name")+" 移除", false)
		} else {
			if !tgProfileContainsID(profile, field, itemID) {
				cur = append(cur, itemID)
				profile[field] = cur
				_ = s.data.PutProfile(ctx, profile)
				repo.InvalidateNodeCaches(ctx, s.cache, s.data)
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
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("✏️ 请回复以下格式重命名订阅：\n<code>/rename sub %d 新名称</code>", idx+1))
		} else {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, fmt.Sprintf("✏️ 请回复以下格式重命名节点：\n<code>/rename %d 新名称</code>", idx+1))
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
		if itemType == "sub" {
			_, _ = s.data.DeleteSubscriptionsAndPruneProfiles(ctx, []string{itemID})
		} else {
			_, _ = s.data.DeleteManualNodesAndPruneProfiles(ctx, []string{itemID})
		}
		repo.InvalidateNodeCaches(ctx, s.cache, s.data)
		s.answerTelegramCallback(ctx, botToken, cbID, "已删除", false)
		s.tgRenderList(ctx, botToken, chatID, userID, messageID, itemType, 0, "", tgCfg)
		return
	}

	// Bind / unbind profile
	if strings.HasPrefix(data, "bind_profile_") {
		pid := strings.TrimPrefix(data, "bind_profile_")
		profiles, err := s.data.ListProfiles(ctx)
		if err != nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "读取订阅组失败", true)
			return
		}
		profile := tgFindProfileByID(profiles, pid)
		if profile == nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "订阅组不存在", true)
			return
		}
		if err := s.updateTelegramBoundProfileID(ctx, userID, pid); err != nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "绑定失败", true)
			return
		}
		s.answerTelegramCallback(ctx, botToken, cbID, "已绑定: "+httpx.StrVal(profile, "name"), false)
		tgSendOrEdit(s, ctx, botToken, chatID, messageID,
			fmt.Sprintf("✅ <b>绑定成功</b>\n\n已绑定到: <b>%s</b>", html.EscapeString(httpx.StrVal(profile, "name"))),
			tgInlineKeyboard([][]tgInlineButton{{{Text: "🔙 返回菜单", CallbackData: "cmd_menu"}}}))
		return
	}
	if data == "unbind_profile" {
		if err := s.updateTelegramBoundProfileID(ctx, userID, ""); err != nil {
			s.answerTelegramCallback(ctx, botToken, cbID, "解除绑定失败", true)
			return
		}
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
		_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, "🔍 <b>搜索节点或订阅</b>\n\n请发送：<code>/search 关键词</code>\n例：<code>/search 香港</code>")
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
		s.answerTelegramCallback(ctx, botToken, cbID, "", false)
	}
}
