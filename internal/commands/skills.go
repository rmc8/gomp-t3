package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// SkillPath is a resolved on-disk SKILL.md location.
type SkillPath struct {
	Path  string
	Scope string
}

// ResolveSkillPath resolves the on-disk SKILL.md for an omp skill command.
func ResolveSkillPath(name, cwd string) *SkillPath {
	bare := name
	if strings.HasPrefix(name, "skill:") {
		bare = name[len("skill:"):]
	}
	if bare == "" {
		return nil
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	home, _ := os.UserHomeDir()
	candidates := []struct {
		dir   string
		scope string
	}{
		{filepath.Join(cwd, ".agents", "skills", bare), "project"},
		{filepath.Join(cwd, ".claude", "skills", bare), "project"},
		{filepath.Join(home, ".agents", "skills", bare), "user"},
		{filepath.Join(home, ".claude", "skills", bare), "user"},
	}
	for _, candidate := range candidates {
		file := filepath.Join(candidate.dir, "SKILL.md")
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			return &SkillPath{Path: file, Scope: candidate.scope}
		}
	}
	return nil
}

// EnrichSkillCommands fills real skill file paths into cached catalog entries.
func EnrichSkillCommands(commands []map[string]any, cwd string) []map[string]any {
	for _, command := range commands {
		if command == nil || command["source"] != "skill" {
			continue
		}
		if p, ok := command["path"]; ok && truthy(p) {
			continue
		}
		name, _ := command["name"].(string)
		resolved := ResolveSkillPath(name, cwd)
		if resolved == nil {
			continue
		}
		command["path"] = resolved.Path
		info, ok := command["sourceInfo"].(map[string]any)
		if !ok || info == nil {
			info = map[string]any{}
			command["sourceInfo"] = info
		}
		if !truthy(info["path"]) {
			info["path"] = resolved.Path
		}
		if !truthy(info["scope"]) {
			info["scope"] = resolved.Scope
		}
	}
	return commands
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case json.Number:
		return x.String() != "0" && x.String() != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}
