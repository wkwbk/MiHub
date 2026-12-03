package ctl

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var protectedSystemDirs = map[string]struct{}{
	"/":               {},
	"/bin":            {},
	"/boot":           {},
	"/dev":            {},
	"/etc":            {},
	"/home":           {},
	"/lib":            {},
	"/lib64":          {},
	"/opt":            {},
	"/proc":           {},
	"/root":           {},
	"/run":            {},
	"/sbin":           {},
	"/sys":            {},
	"/tmp":            {},
	"/usr":            {},
	"/usr/local":      {},
	"/usr/local/bin":  {},
	"/var":            {},
	"/var/lib":        {},
}

func isProtectedDir(cleaned string) bool {
	if _, ok := protectedSystemDirs[cleaned]; ok {
		return true
	}
	if vol := filepath.VolumeName(cleaned); vol != "" {
		rest := strings.TrimPrefix(cleaned, vol)
		if rest == "" || rest == `\` || rest == "/" {
			return true
		}
	}
	return false
}

// ValidateSafePurgePath verifies that rawPath is an absolute non-system path safe for recursive deletion.
func ValidateSafePurgePath(rawPath, label string) (string, error) {
	if label == "" {
		label = "目标路径"
	}
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: <empty>", label)
	}

	var canonical string
	if strings.HasPrefix(trimmed, "/") {
		canonical = path.Clean(trimmed)
	} else if filepath.IsAbs(trimmed) {
		canonical = filepath.Clean(trimmed)
	} else {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: %s", label, trimmed)
	}

	if isProtectedDir(canonical) {
		return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s", label, canonical)
	}

	if resolved, err := filepath.EvalSymlinks(canonical); err == nil {
		cleanResolved := resolved
		if strings.HasPrefix(cleanResolved, "/") {
			cleanResolved = path.Clean(cleanResolved)
		} else {
			cleanResolved = filepath.Clean(cleanResolved)
		}
		if isProtectedDir(cleanResolved) {
			return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s -> %s", label, canonical, cleanResolved)
		}
	}
	return canonical, nil
}

func removeGlob(pattern string) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return
	}
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

func (a *App) removeServiceUnit(name, binPath string) {
	_, _ = a.Runner.CombinedOutput("systemctl", "stop", name+".service")
	_, _ = a.Runner.CombinedOutput("systemctl", "disable", "--quiet", name+".service")
	_ = os.Remove(filepath.Join(a.Cfg.SystemdDir, name+".service"))
	_ = os.Remove(binPath)
	removeGlob(binPath + ".new.*")
}

func (a *App) cmdUninstall(args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if err := a.requireSystemd(); err != nil {
		return err
	}

	opts, err := ParseUninstallOptions(args)
	if err != nil {
		return err
	}

	dataDir := a.Cfg.ResolveMasterDataDir()

	if opts.Target == "worker" || opts.Target == "all" {
		a.removeServiceUnit("mihub-worker", a.Cfg.WorkerBin)
		removeGlob(filepath.Join(a.Cfg.WorkerEtcDir, "worker.env.tmp.*"))
		if opts.Purge {
			canonicalWorkerDir, pErr := ValidateSafePurgePath(a.Cfg.WorkerEtcDir, "Worker 配置目录")
			if pErr != nil {
				return pErr
			}
			if err := os.RemoveAll(canonicalWorkerDir); err != nil {
				return err
			}
		}
		a.logOK("已卸载 mihub-worker 服务与二进制文件。")
	}

	if opts.Target == "master" || opts.Target == "all" {
		a.removeServiceUnit("mihub-master", a.Cfg.MasterBin)
		if cErr := a.RemoveMihubCaddyConfig(); cErr != nil {
			a.logWarn("摘除 Caddy 配置时发生异常，已保留原配置，请手动检查 %s: %v", a.Cfg.Caddyfile, cErr)
		}
		if opts.Purge {
			canonicalDataDir, pErr := ValidateSafePurgePath(dataDir, "Master 数据目录")
			if pErr != nil {
				return pErr
			}
			if err := os.RemoveAll(canonicalDataDir); err != nil {
				return err
			}
			_ = os.Remove(filepath.Join(a.Cfg.CLIDir, "master.env"))
			a.logOK("已卸载 mihub-master 服务、二进制文件及数据/配置目录。")
		} else {
			a.logOK("已卸载 mihub-master 服务与二进制文件。")
			a.logInfo("已保留数据目录 %s 与配置目录 %s（如需彻底删除请追加 --purge）。", dataDir, a.Cfg.CLIDir)
		}
	}

	_, _ = a.Runner.CombinedOutput("systemctl", "daemon-reload")
	_, _ = a.Runner.CombinedOutput("systemctl", "reset-failed", "mihub-master.service", "mihub-worker.service")

	if !a.IsMasterInstalled() && !a.IsWorkerInstalled() {
		if opts.Purge {
			canonicalCLIDir, pErr := ValidateSafePurgePath(a.Cfg.CLIDir, "CLI 配置目录")
			if pErr != nil {
				return pErr
			}
			if err := os.RemoveAll(canonicalCLIDir); err != nil {
				return err
			}
			a.logOK("已清理配置目录 %s。", a.Cfg.CLIDir)
		}
		removeGlob(a.Cfg.CLIBin + ".new.*")
		removeGlob(a.Cfg.MasterBin + ".new.*")
		_ = os.Remove(a.Cfg.MasterBin)
		_ = os.Remove(a.Cfg.CLIBin)
		a.logOK("卸载流程完成。")
		a.logOK("已自清理快捷管理命令 %s（若当前 shell 曾缓存路径可执行 hash -r）。", a.Cfg.CLIBin)
	} else {
		a.logOK("卸载流程完成（检测到仍有其他 MiHub 组件存在，已保留 %s）。", a.Cfg.CLIBin)
	}
	return nil
}
