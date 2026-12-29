package evidence

import (
	"regexp"
	"runtime"
	"strings"
	"sync"
)

const (
	thisFile = "internal/evidence/place.go"
	module   = "github.com/felipeafreitas/agregado/"
)

// root is what the path of every source file of this module starts with in
// this binary: the module path under -trimpath, the checkout without it.
var root = func() string {
	_, file, _, _ := runtime.Caller(0)
	return strings.TrimSuffix(file, thisFile)
}()

// helpers are the functions Helper was called from, by runtime name.
var helpers sync.Map

// Helper marks its caller as one that many functions share to log or answer
// an error. It is then never a record's place; the function that called it
// is. Call it first thing in the helper, like testing.T.Helper.
func Helper() {
	var pcs [1]uintptr
	runtime.Callers(2, pcs[:])
	frame, _ := runtime.CallersFrames(pcs[:]).Next()
	if _, known := helpers.Load(frame.Function); !known {
		helpers.Store(frame.Function, true)
	}
}

// caller is the app's function that reported the failure: the innermost one
// that is neither in this package nor a Helper.
func caller() (file, function string) {
	pcs := make([]uintptr, 32)
	pcs = pcs[:runtime.Callers(2, pcs)]
	return place(pcs)
}

// place is the first of pcs in the app's own code; both are blank if there is
// none.
func place(pcs []uintptr) (file, function string) {
	frames := runtime.CallersFrames(pcs)
	for {
		frame, more := frames.Next()
		if file, ok := inRepo(frame.File); ok && !strings.HasPrefix(frame.Function, module+"internal/evidence.") {
			if _, helper := helpers.Load(frame.Function); !helper {
				return file, funcName(frame.Function)
			}
		}
		if !more {
			return "", ""
		}
	}
}

func inRepo(file string) (string, bool) { return strings.CutPrefix(file, root) }

var (
	// closure is a part of a runtime name that stands for no named function.
	closure   = regexp.MustCompile(`^((func|gowrap|deferwrap)?[0-9]+)$`)
	validFunc = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)
)

// funcName is a runtime name as the format writes it: "App.show" for
// ".../shelf.(*App).show.func1". It is "" when nothing fitting is left.
func funcName(name string) string {
	name = strings.ReplaceAll(name, "[...]", "")
	name = name[strings.LastIndex(name, "/")+1:]
	_, name, _ = strings.Cut(name, ".") // the package
	name = strings.NewReplacer("(*", "", ")", "").Replace(name)
	name = strings.TrimSuffix(name, "-fm")
	var parts []string
	for _, part := range strings.Split(name, ".") {
		if closure.MatchString(part) || len(parts) == 2 {
			break
		}
		parts = append(parts, part)
	}
	name = strings.Join(parts, ".")
	if !validFunc.MatchString(name) || len(name) > 120 {
		return ""
	}
	return name
}
