package telegram

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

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

func tgNodeDisplayName(nodeURI string) string {
	info := core.ParseNodeInfo(nodeURI)
	if strings.TrimSpace(info.Name) != "" {
		return strings.TrimSpace(info.Name)
	}
	if idx := strings.LastIndex(nodeURI, "#"); idx >= 0 && idx+1 < len(nodeURI) {
		return strings.TrimSpace(nodeURI[idx+1:])
	}
	return ""
}
