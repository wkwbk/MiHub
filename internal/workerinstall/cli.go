package workerinstall

import (
	"fmt"
	"strings"
)

// DetectLinuxArch normalizes a GOARCH/uname architecture string to amd64 or arm64.
func DetectLinuxArch(goarch string) (string, error) {
	switch goarch {
	case "amd64", "x86_64":
		return "amd64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("不支持的 CPU 架构: %s（仅支持 amd64 / arm64）", goarch)
	}
}

// SplitFlagArg splits `--flag=val` into its flag name and inline value.
func SplitFlagArg(arg string) (flagName, inlineVal string, hasInline bool) {
	if idx := strings.IndexByte(arg, '='); idx > 0 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}

// ConsumeFlagValue returns the inline value or consumes args[idx+1] for a CLI option.
func ConsumeFlagValue(args []string, idx int, inlineVal string, hasInline bool) (string, int, error) {
	if hasInline {
		return inlineVal, idx, nil
	}
	if idx+1 >= len(args) {
		return "", idx, fmt.Errorf("参数 %s 缺少取值", args[idx])
	}
	return args[idx+1], idx + 1, nil
}
