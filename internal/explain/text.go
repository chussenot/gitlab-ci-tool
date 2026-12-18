package explain

import (
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/render"
)

// Text renders the explanation for people:
//
//	build.image = "golang:1.25"
//	  written at  .gitlab-ci.yml:4:10
//	  include     .gitlab-ci.yml
//	  overrides   "alpine" (by extends)
//	    written at  templates/base.yml:2:10
//	    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
//	    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
//	derivation
//	  <render.Derivation of the value>
//
// Override steps are shown by their overrides lines, not as via lines.
// The output ends with a newline and depends only on the explanation.
func (e *Explanation) Text() string {
	var sb strings.Builder
	sb.WriteString(e.Path.Dotted() + " = " + e.Value + "\n")
	writeEnclosing(&sb, e.Enclosing, "  ")
	writeDerived(&sb, e.Derived, "  ")
	sb.WriteString("derivation\n")
	for _, l := range strings.SplitAfter(render.Derivation(e.deriv, e.graph.docName()), "\n") {
		if l != "" {
			sb.WriteString("  " + l)
		}
	}
	return sb.String()
}

// Text renders the trace for people: the job and its position, then each
// group with its leaves, each with its position, steps and overrides.
func (t *JobTrace) Text() string {
	var sb strings.Builder
	sb.WriteString("job " + t.Job)
	if t.Pos != nil {
		sb.WriteString(" at " + t.Pos.String())
	}
	sb.WriteString("\n")
	if x := t.Expanded; x != nil {
		sb.WriteString("  expanded    from job " + x.From)
		if x.Pos != nil {
			sb.WriteString(" at " + x.Pos.String())
		}
		sb.WriteString(", instance " + strconv.Itoa(x.Instance) + "/" + strconv.Itoa(x.Total))
		if x.Row != nil {
			sb.WriteString(", matrix row at " + x.Row.String())
		}
		if len(x.Combination) > 0 {
			sb.WriteString(", combination " + strings.Join(x.Combination, ", "))
		}
		sb.WriteString("\n")
	}
	if len(t.Includes) > 1 {
		sb.WriteString("  include     " + chainText(t.Includes) + "\n")
	}
	for _, gr := range t.Groups {
		switch gr.Source {
		case SourceOwn:
			sb.WriteString("own file " + gr.File + "\n")
		case SourceInclude:
			sb.WriteString("include " + gr.File + "\n")
		case SourceExtends:
			sb.WriteString("extends " + chainLinks(gr.Chain) + "\n")
		case SourceReference:
			sb.WriteString("reference " + gr.Target)
			if gr.Tag != nil {
				sb.WriteString(" at " + gr.Tag.String())
			}
			sb.WriteString("\n")
		case SourceInjected:
			sb.WriteString("injected\n")
		case SourceDefault:
			sb.WriteString("inherited from default:\n")
		case SourceVariables:
			sb.WriteString("received global variables\n")
		case SourceImplicit:
			sb.WriteString("GitLab implicit defaults\n")
		}
		for _, en := range gr.Entries {
			sb.WriteString("  " + en.Key.Dotted() + " = " + en.Value + "\n")
			writeEnclosing(&sb, en.Enclosing, "    ")
			writeDerived(&sb, en.Derived, "    ")
		}
	}
	return sb.String()
}

// Text renders the uses, one per line: `role path = value (op at pos)`.
func (u *Uses) Text() string {
	var sb strings.Builder
	for _, x := range u.Uses {
		p := x.Path.Dotted()
		if p == "" {
			p = "(root)"
		}
		sb.WriteString(x.Role + " " + p + " = " + x.Value + " (" + x.Op + " at " + x.Pos.String() + ")\n")
	}
	return sb.String()
}

func writeEnclosing(sb *strings.Builder, es []Enclosing, pad string) {
	for _, x := range es {
		of := x.Of.Dotted()
		if of == "" {
			of = "(root)"
		}
		sb.WriteString(pad + "within      " + of + ": " + stepText(x.Step) + "\n")
	}
}

func writeDerived(sb *strings.Builder, d Derived, pad string) {
	for _, o := range d.Origins {
		switch {
		case o.Pos != nil:
			sb.WriteString(pad + "written at  " + o.Pos.String() + "\n")
			if len(o.Includes) > 1 {
				sb.WriteString(pad + "include     " + chainText(o.Includes) + "\n")
			}
		default:
			line := pad + o.Op + "    " + o.Reason
			if o.Upstream != "" {
				line += " (" + o.Upstream + ")"
			}
			sb.WriteString(line + "\n")
		}
	}
	for _, s := range d.Steps {
		if s.Op == "override" {
			continue
		}
		sb.WriteString(pad + "via         " + stepText(s) + "\n")
	}
	for _, o := range d.Overrides {
		v := o.Value
		if v == "" {
			v = "a value"
		} else {
			v = strconv.Quote(v)
		}
		line := pad + "overrides   " + v + " (by "
		if o.Cause != "" {
			line += o.Cause
		} else {
			line += o.Op
		}
		sb.WriteString(line + ")\n") // the derivation does not carry the causing operation's site, only the winner's (shown as "written at")
		writeDerived(sb, o.Lost, pad+"  ")
	}
}

func stepText(s Step) string {
	at := ""
	if s.Pos != nil {
		at = " at " + s.Pos.String()
	}
	switch s.Op {
	case "extends":
		return "extends " + chainLinks(s.Chain)
	case "reference":
		t := "!reference " + s.Target
		if s.Tag != nil {
			t += " at " + s.Tag.String()
		}
		return t
	case "alias":
		return "alias *" + s.Anchor + at
	case "include-merge":
		return "include-merge of " + strings.Join(s.Docs, ", ")
	}
	t := s.Op + at
	if s.Detail != "" {
		t += " {" + s.Detail + "}"
	}
	return t
}

func chainLinks(c []ExtendsLink) string {
	parts := make([]string, len(c))
	for i, l := range c {
		parts[i] = l.Name
		if l.Pos != nil {
			parts[i] += " (" + l.Pos.String() + ")"
		}
	}
	return strings.Join(parts, " → ")
}

func (g *Graph) docName() render.DocName {
	if g == nil {
		return nil
	}
	return g.Name
}
