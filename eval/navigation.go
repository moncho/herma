package eval

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Only relax an existing batch-root flag when we can account for the entire
// command. Never run shell code, expand globs or consult the caller's env.
type navigation struct {
	batch, cwd, root, session string
	vars                      map[string]string
}

func safeNavigation(cmd, root, dir, home, session string) bool {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil || len(file.Stmts) == 0 {
		return false
	}
	n := navigation{filepath.Dir(root), dir, root, session, map[string]string{
		"HOME": home, "CLAUDE_CONFIG_DIR": filepath.Join(session, "home", ".claude"),
	}}
	for _, s := range file.Stmts {
		if !n.statement(s, false) {
			return false
		}
	}
	return true
}

func (n navigation) word(parts []syntax.WordPart) (string, bool) {
	var b strings.Builder
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if strings.ContainsAny(p.Value, "\\*?[]{}~") {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				return "", false
			}
			v, ok := n.word(p.Parts)
			if !ok {
				return "", false
			}
			b.WriteString(v)
		case *syntax.ParamExp:
			v, ok := n.vars[p.Param.Value]
			if !ok || p.Excl || p.Length || p.Width || p.Index != nil || p.Slice != nil || p.Repl != nil || p.Names != 0 || p.Exp != nil {
				return "", false
			}
			b.WriteString(v)
		default:
			return "", false
		}
	}
	return b.String(), true
}

func (n navigation) path(arg string) string {
	if filepath.IsAbs(arg) {
		return filepath.Clean(arg)
	}
	return filepath.Join(n.cwd, arg)
}

func (n navigation) local(arg string) bool {
	if arg == "" || strings.ContainsAny(arg, "*?[]\\") || slices.Contains(strings.Split(arg, "/"), "..") {
		return false
	}
	p := n.path(arg)
	return within(p, n.root) || within(p, n.session)
}

var shortFlags = regexp.MustCompile("^-[alARrdinqEv]+$")
var headCount = regexp.MustCompile("^-[0-9]+$")

func (n *navigation) statement(s *syntax.Stmt, piped bool) bool {
	if s == nil || s.Background || s.Coprocess || s.Negated {
		return false
	}
	for _, r := range s.Redirs {
		if r.Op != syntax.RdrOut || r.Word.Lit() != "/dev/null" {
			return false
		}
	}
	if b, ok := s.Cmd.(*syntax.BinaryCmd); ok {
		switch b.Op {
		case syntax.Pipe:
			left, right := *n, *n
			return left.statement(b.X, true) && right.statement(b.Y, true)
		case syntax.AndStmt:
			return !piped && n.statement(b.X, false) && n.statement(b.Y, false)
		}
	}
	c, ok := s.Cmd.(*syntax.CallExpr)
	if !ok {
		return false
	}
	if len(c.Assigns) > 0 {
		if piped || len(c.Args) != 0 {
			return false
		}
		for _, a := range c.Assigns {
			if a.Name == nil || a.Append || a.Index != nil || a.Value == nil || a.Array != nil {
				return false
			}
			v, ok := n.word(a.Value.Parts)
			if !ok || !filepath.IsAbs(v) || filepath.Clean(v) != n.batch {
				return false
			}
			n.vars[a.Name.Value] = v
		}
		return true
	}
	var args []string
	for _, w := range c.Args {
		v, ok := n.word(w.Parts)
		if !ok {
			return false
		}
		args = append(args, v)
	}
	if len(args) == 0 {
		return false
	}
	a := args[1:]
	switch args[0] {
	case "cd":
		if piped || len(a) != 1 || !filepath.IsAbs(a[0]) || (!n.local(a[0]) && n.path(a[0]) != n.batch) {
			return false
		}
		n.cwd = n.path(a[0])
		return true
	case "echo":
		return true
	case "printf":
		return len(a) > 0 && !strings.HasPrefix(a[0], "-")
	case "env":
		return len(a) == 0
	case "command":
		return slices.Equal(a, []string{"-v", "herma"})
	case "cut":
		return piped && slices.Equal(a, []string{"-d=", "-f1"})
	case "head":
		return piped && len(a) == 1 && headCount.MatchString(a[0])
	case "find":
		// Require explicit local starting points. Only allow non-executing filters.
		i := 0
		for i < len(a) && !strings.HasPrefix(a[i], "-") {
			if !n.local(a[i]) {
				return false
			}
			i++
		}
		return i > 0 && (i == len(a) || slices.Equal(a[i:], []string{"-type", "f"}) || slices.Equal(a[i:], []string{"-not", "-path", "*/.git*"}))
	case "ls", "cat", "grep":
		for len(a) > 0 && shortFlags.MatchString(a[0]) {
			a = a[1:]
		}
		if args[0] == "grep" {
			if len(a) == 0 || strings.HasPrefix(a[0], "-") {
				return false
			}
			a = a[1:]
			if len(a) == 0 {
				return piped && n.cwd != n.batch
			}
		}
		if len(a) == 0 {
			return n.local(".")
		}
		for _, arg := range a {
			if strings.HasPrefix(arg, "-") || !n.local(arg) {
				return false
			}
		}
		return true
	}
	return false
}
