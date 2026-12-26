package cli

import (
	"fmt"
	"slices"
	"strings"
)

// flag is one option a command accepts. Every option is a switch except those
// with takesValue, which read the next argument.
type flag struct {
	long       string
	short      byte
	takesValue bool
}

type parsed struct {
	cmd command
	// seen holds each long name given, with its values for takesValue flags,
	// in the order given, so the last of --public/--private can win.
	seen     map[string][]string
	order    []string
	operands []string
	help     bool
}

// errorf is an error under the command's name.
func (p parsed) errorf(format string, a ...any) error {
	return fmt.Errorf("rpo %s: %w", p.cmd.name, fmt.Errorf(format, a...))
}

// misuse is err, or nothing when it is nil, followed by the command's usage.
func (p parsed) misuse(err error) error {
	return &usageError{err: err, usage: p.cmd.usage + "\n"}
}

func (p parsed) has(long string) bool { _, ok := p.seen[long]; return ok }

func (p parsed) value(long string) string {
	v := p.seen[long]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// last returns whichever of names was given last, or "" if none was.
func (p parsed) last(names ...string) string {
	for _, v := range slices.Backward(p.order) {
		for _, n := range names {
			if v == n {
				return n
			}
		}
	}
	return ""
}

// parseArgs takes options anywhere on the line and bundled short switches
// (-uh). -h/--help wins over everything else on the line, including an
// unknown option, so asking for usage never fails. `--` is not an
// end-of-options marker: no operand here can start with a dash.
func parseArgs(cmd command, args []string) (parsed, error) {
	p := parsed{cmd: cmd, seen: map[string][]string{}}
	for _, a := range args {
		if a == "-h" || a == "--help" || (len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.Contains(a, "h")) {
			p.help = true
			return p, nil
		}
	}
	find := func(match func(flag) bool) (flag, bool) {
		for _, f := range cmd.flags {
			if match(f) {
				return f, true
			}
		}
		return flag{}, false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "--"):
			name, val, hasVal := strings.Cut(a[2:], "=")
			f, ok := find(func(f flag) bool { return f.long == name })
			if !ok || name == "" || (hasVal && !f.takesValue) {
				return p, p.errorf("unknown option: %s", a)
			}
			if f.takesValue && !hasVal {
				if i+1 >= len(args) {
					return p, p.errorf("option --%s needs a value", name)
				}
				i++
				val = args[i]
			}
			p.seen[f.long] = append(p.seen[f.long], val)
			p.order = append(p.order, f.long)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			for j := 1; j < len(a); j++ {
				f, ok := find(func(f flag) bool { return f.short == a[j] && !f.takesValue })
				if !ok {
					return p, p.errorf("unknown option: -%c", a[j])
				}
				p.seen[f.long] = append(p.seen[f.long], "")
				p.order = append(p.order, f.long)
			}
		default:
			p.operands = append(p.operands, a)
		}
	}
	return p, nil
}

// operand returns the one operand, "" when there is none, and an error for
// more than one. An empty string still counts as one, so `get ” x` is
// refused rather than taken as `get x`.
func (p parsed) operand(what string) (string, bool, error) {
	switch len(p.operands) {
	case 0:
		return "", false, nil
	case 1:
		return p.operands[0], true, nil
	default:
		return "", false, p.errorf("expected at most one %s", what)
	}
}
