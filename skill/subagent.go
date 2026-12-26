package skill

import (
	"strings"

	"github.com/bizshuk/agentsdk/utils/frontmatter"
)

// SubAgent is one subagent definition (markdown frontmatter + body prompt).
type SubAgent struct {
	Name        string
	Description string
	Provider    string
	Model       string
	Tools       []string
	Prompt      string // markdown body = system prompt of the subagent
}

// ParseDef parses one definition; fallbackName is used when frontmatter
// has no name (typically the file base name).
func ParseDef(fallbackName, content string) SubAgent {
	fields, body, _ := frontmatter.Parse(content)
	name := fields["name"]
	if name == "" {
		name = fallbackName
	}
	return SubAgent{
		Name:        name,
		Description: fields["description"],
		Provider:    fields["provider"],
		Model:       fields["model"],
		Tools:       frontmatter.List(fields["tools"]),
		Prompt:      strings.TrimSpace(body),
	}
}

// DiscoverDefs loads every <dir>/*.md definition, sorted by name.
//
// Deprecated: use Registry.DiscoverSubagents and Registry.Subagents so
// multiple discovery roots share the same override semantics as skills and
// commands.
func DiscoverDefs(dir string) ([]SubAgent, error) {
	r := NewRegistry()
	if err := r.DiscoverSubagents(dir); err != nil {
		return nil, err
	}
	defs := r.Subagents()
	if len(defs) == 0 {
		return nil, nil
	}
	return defs, nil
}
