package main

import (
	"os"
	"path/filepath"
	"strings"
)

type desktopPaths struct {
	DataDir        string
	DatabasePath   string
	PluginsDir     string
	BrowserDataDir string
	ResumeFile     string
	LogFile        string
}

type desktopPathInputs struct {
	dataBase   string
	executable string
	workingDir string
	getenv     func(string) string
}

func desktopPathsFrom(inputs desktopPathInputs) desktopPaths {
	dataDir := filepath.Join(inputs.dataBase, "get-hired")
	getenv := inputs.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	p := desktopPaths{
		DataDir:        dataDir,
		DatabasePath:   filepath.Join(dataDir, "get-hired.db"),
		PluginsDir:     resolveDesktopPluginsDir(inputs.executable, inputs.workingDir),
		BrowserDataDir: filepath.Join(dataDir, "browser"),
		ResumeFile:     filepath.Join(dataDir, "resume.pdf"),
		LogFile:        filepath.Join(dataDir, "get-hired.log"),
	}
	if value := strings.TrimSpace(getenv("GH_DB")); value != "" {
		p.DatabasePath = value
	}
	if value := strings.TrimSpace(getenv("GH_PLUGINS_DIR")); value != "" {
		p.PluginsDir = value
	}
	if value := strings.TrimSpace(getenv("GH_BROWSER_DATA_DIR")); value != "" {
		p.BrowserDataDir = value
	}
	if value := strings.TrimSpace(getenv("GH_RESUME_FILE")); value != "" {
		p.ResumeFile = value
	}
	return p
}

func resolveDesktopPluginsDir(executable, workingDir string) string {
	var candidates []string
	if executable != "" {
		exeDir := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(exeDir, "plugins"),
			filepath.Join(exeDir, "..", "Resources", "plugins"),
		)
	}
	if workingDir != "" {
		candidates = append(candidates, filepath.Join(workingDir, "plugins"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return "plugins"
}

func resolveDesktopPaths() (desktopPaths, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return desktopPaths{}, err
	}
	exe, _ := os.Executable()
	wd, _ := os.Getwd()
	return desktopPathsFrom(desktopPathInputs{
		dataBase:   base,
		executable: exe,
		workingDir: wd,
		getenv:     os.Getenv,
	}), nil
}

func (p desktopPaths) applyEnvironment() {
	setIfEmpty("GH_RESUME_FILE", p.ResumeFile)
	setIfEmpty("GH_BROWSER_DATA_DIR", p.BrowserDataDir)
}

func setIfEmpty(key, value string) {
	if strings.TrimSpace(os.Getenv(key)) == "" && value != "" {
		_ = os.Setenv(key, value)
	}
}
