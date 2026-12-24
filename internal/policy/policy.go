package policy

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ModelPolicy is the subagent model restriction policy. The same rules are
// embedded into omp as a TypeScript guard; this Go copy evaluates the same
// rules for launch decisions.
type ModelPolicy struct {
	Allowed    []string
	Disallowed []string
	Active     bool
	Prompt     string
	summary    string
	allowRules []rule
	denyRules  []rule
}

type rule struct {
	qualified bool
	re        *regexp.Regexp
}

var controlOrSpace = regexp.MustCompile(`[\x00-\x1f\x7f]`)

// FromEnv builds the policy from the process environment.
func FromEnv() (*ModelPolicy, error) {
	return FromLookup(os.LookupEnv)
}

// FromLookup builds the policy from an environment lookup function.
func FromLookup(lookup func(string) (string, bool)) (*ModelPolicy, error) {
	read := func(name string, defaults []string) ([]string, error) {
		raw, ok := lookup(name)
		if !ok {
			return append([]string(nil), defaults...), nil
		}
		if strings.TrimSpace(raw) == "" {
			return []string{}, nil
		}
		parts := strings.Split(raw, ",")
		values := make([]string, 0, len(parts))
		for _, part := range parts {
			v := strings.TrimSpace(part)
			if v == "" || containsSpaceOrControl(v) {
				return nil, fmt.Errorf("%s must contain comma-separated model IDs or * patterns, not display names or empty entries.", name) //nolint:staticcheck // error text matches the upstream omp-t3 contract
			}
			values = append(values, v)
		}
		return dedupe(values), nil
	}

	allowed, err := read("OMPT3_SUBAGENT_ALLOWED_MODELS", []string{
		"glm-5.3-flash", "gemini-3.8-flash", "deepseek-v4.1-flash",
	})
	if err != nil {
		return nil, err
	}
	disallowed, err := read("OMPT3_SUBAGENT_DISALLOWED_MODELS", []string{
		"gpt-*sol*", "*opus*", "glm-5.3", "glm-5.3:*",
	})
	if err != nil {
		return nil, err
	}
	active := len(allowed) > 0 || len(disallowed) > 0
	p := &ModelPolicy{
		Allowed:    allowed,
		Disallowed: disallowed,
		Active:     active,
	}
	for _, pattern := range allowed {
		r, err := compileRule(pattern)
		if err != nil {
			return nil, err
		}
		p.allowRules = append(p.allowRules, r)
	}
	for _, pattern := range disallowed {
		r, err := compileRule(pattern)
		if err != nil {
			return nil, err
		}
		p.denyRules = append(p.denyRules, r)
	}
	allowedText := strings.Join(allowed, ", ")
	if allowedText == "" {
		allowedText = "any explicit model"
	}
	disallowedText := strings.Join(disallowed, ", ")
	if disallowedText == "" {
		disallowedText = "none"
	}
	p.summary = fmt.Sprintf("Allowed: %s. Disallowed: %s. Disallowed rules take precedence.", allowedText, disallowedText)
	if active {
		p.Prompt = strings.Join([]string{
			"## Subagent model policy (enforced by gomp-t3)",
			p.summary,
			"These restrictions apply to subagents only; the parent model is unchanged.",
			"Use T3 delegate_task for subagents. Native task is blocked while this policy is active.",
			"Before delegating, use orchestrator_capabilities to find available model IDs. Set target.model explicitly on every call, including nested delegations; never inherit the parent model.",
			"Rules match model IDs case-insensitively. Unqualified rules match the final /-separated model name; qualified rules match the full ID. Only * is a wildcard. Use the catalog ID, not a display name.",
			"Prohibited or omitted models return an error before delegation. Retry with an allowed model; do not bypass the policy through another tool or command.",
		}, "\n")
	}
	return p, nil
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func containsSpaceOrControl(s string) bool {
	if controlOrSpace.MatchString(s) {
		return true
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return !utf8.ValidString(s)
}

var regexSpecial = regexp.MustCompile(`[.*+?^${}()|[\]\\]`)

func compileRule(pattern string) (rule, error) {
	parts := strings.Split(pattern, "*")
	for i, part := range parts {
		parts[i] = regexSpecial.ReplaceAllStringFunc(part, func(s string) string {
			return `\` + s
		})
	}
	source := strings.Join(parts, ".*")
	re, err := regexp.Compile("(?i)^" + source + "$")
	if err != nil {
		return rule{}, err
	}
	return rule{qualified: strings.Contains(pattern, "/"), re: re}, nil
}

func (p *ModelPolicy) matches(rules []rule, model string) bool {
	for _, r := range rules {
		candidate := model
		if !r.qualified {
			if idx := strings.LastIndex(model, "/"); idx >= 0 {
				candidate = model[idx+1:]
			}
		}
		if r.re.MatchString(candidate) {
			return true
		}
	}
	return false
}

// CheckModel validates one explicit target.model value. It returns the denial
// reason, or "" when the model is allowed.
func (p *ModelPolicy) CheckModel(model string) string {
	if !p.Active {
		return ""
	}
	if model == "" || strings.TrimSpace(model) != model || containsSpaceOrControl(model) {
		return "Subagent model policy: set target.model explicitly to an allowed catalog model ID; parent-model inheritance is blocked. " + p.summary
	}
	if p.matches(p.denyRules, model) || (len(p.Allowed) > 0 && !p.matches(p.allowRules, model)) {
		encoded, _ := json.Marshal(model)
		return "Subagent model policy rejected " + string(encoded) + ". " + p.summary + " Retry delegate_task with an allowed model."
	}
	return ""
}

var delegateToolRe = regexp.MustCompile(`^(?:mcp__t3[-_]code__)?delegate_task$`)

// CheckTool evaluates one tool call. params is the decoded input object.
func (p *ModelPolicy) CheckTool(name string, params any) string {
	if !p.Active {
		return ""
	}
	if name == "task" {
		return "Subagent model policy: native task is blocked because its resolved model cannot be checked here. Use T3 delegate_task with an explicit allowed target.model."
	}
	if delegateToolRe.MatchString(name) {
		model := ""
		if obj, ok := params.(map[string]any); ok {
			if target, ok := obj["target"].(map[string]any); ok {
				if m, ok := target["model"].(string); ok {
					model = m
				}
			}
		}
		return p.CheckModel(model)
	}
	return ""
}
