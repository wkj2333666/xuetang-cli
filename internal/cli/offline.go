package cli

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkj2333666/xuetang-cli/internal/version"
	"github.com/wkj2333666/xuetang-cli/skills"
)

const skillName = "xuetang-cli"

func (a *app) explicitJSON() bool {
	return a.json || a.format == "json" && (a.root.PersistentFlags().Changed("format") || os.Getenv("XT_CLI_FORMAT") == "json")
}

func (a *app) offline() {
	a.add(a.root, "version", "Show build information", func(context.Context, []string) (any, error) { return version.Current(), nil })
	g := group(a.root, "skill", "Use the embedded agent skill offline")
	a.add(g, "print", "Print the bundled skill", func(context.Context, []string) (any, error) {
		md, err := skills.FS.ReadFile(skillName + "/SKILL.md")
		if err != nil {
			return nil, err
		}
		if !a.explicitJSON() {
			_, err = a.root.OutOrStdout().Write(md)
			return nil, err
		}
		ref, err := skills.FS.ReadFile(skillName + "/references/commands.md")
		return map[string]string{"name": skillName, "skill_md": string(md), "commands_md": string(ref)}, err
	})
	var target string
	install := a.add(g, "install", "Install the bundled skill", func(context.Context, []string) (any, error) { return installSkill(target) })
	install.Flags().StringVar(&target, "target", "agents", "Destination (claude, codex, agents or a directory)")
	completion := a.add(a.root, "completion <bash|zsh|fish|powershell>", "Generate shell completion scripts", func(_ context.Context, args []string) (any, error) {
		var b bytes.Buffer
		var err error
		switch args[0] {
		case "bash":
			err = a.root.GenBashCompletionV2(&b, true)
		case "zsh":
			err = a.root.GenZshCompletion(&b)
		case "fish":
			err = a.root.GenFishCompletion(&b, true)
		case "powershell":
			err = a.root.GenPowerShellCompletionWithDesc(&b)
		default:
			return nil, invalid("expected bash, zsh, fish or powershell")
		}
		if err != nil {
			return nil, err
		}
		if a.explicitJSON() {
			return map[string]string{"shell": args[0], "script": b.String()}, nil
		}
		_, err = b.WriteTo(a.root.OutOrStdout())
		return nil, err
	})
	completion.ValidArgs = []string{"bash", "zsh", "fish", "powershell"}
}

func installSkill(target string) (any, error) {
	switch target {
	case "claude", "codex", "agents":
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		target = filepath.Join(home, "."+target, "skills")
	case "":
		return nil, invalid("missing installation target")
	}
	dir := filepath.Clean(target)
	if filepath.Base(dir) != skillName {
		dir = filepath.Join(dir, skillName)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	var files []string
	err = fs.WalkDir(skills.FS, skillName, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == skillName {
			return err
		}
		rel := filepath.FromSlash(strings.TrimPrefix(path, skillName+"/"))
		if d.IsDir() {
			return root.MkdirAll(rel, 0755)
		}
		data, err := skills.FS.ReadFile(path)
		if err != nil {
			return err
		}
		if err = root.WriteFile(rel, data, 0644); err != nil {
			return err
		}
		files = append(files, filepath.Join(dir, rel))
		return nil
	})
	return map[string]any{"name": skillName, "path": dir, "files": files}, err
}
