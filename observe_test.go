package jenny_test

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/sdboyer/jenny"
)

var errBoom = errors.New("boom")

// recorder is an observer that keeps every Call it's told of.
type recorder struct{ calls []jenny.Call }

func (r *recorder) observe(c jenny.Call) { r.calls = append(r.calls, c) }

// lines returns each Call recorded, as callLine writes it.
func (r *recorder) lines() []string {
	out := make([]string, len(r.calls))
	for i, c := range r.calls {
		out[i] = callLine(c)
	}
	return out
}

// callLine writes a Call as its kind and name, then what it holds, leaving
// out what's empty.
func callLine(c jenny.Call) string {
	s := c.Kind.String() + " " + c.Name
	if len(c.In) != 0 {
		s += " in=" + values(c.In)
	}
	if len(c.Out) != 0 {
		s += " out=" + values(c.Out)
	}
	if len(c.Files) != 0 {
		fl := make([]any, len(c.Files))
		for i, f := range c.Files {
			fl[i] = f
		}
		s += " files=" + values(fl)
	}
	if c.Err != nil {
		s += " err=" + c.Err.Error()
	}
	return s
}

func values(vs []any) string {
	out := make([]string, len(vs))
	for i, v := range vs {
		switch v := v.(type) {
		case Type:
			out[i] = v.Name
		case *Type:
			out[i] = "nil"
			if v != nil {
				out[i] = v.Name
			}
		case Group:
			out[i] = v.Name
		case jenny.File:
			out[i] = v.Path() + " (" + v.FromString() + ")"
		default:
			out[i] = fmt.Sprint(v)
		}
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// observed runs j with a recorder, and checks that it returns what Generate
// does.
func observed[I any](t *testing.T, j jenny.Jenny[I], in ...I) (*recorder, jenny.Files, error) {
	t.Helper()
	rec := new(recorder)
	fl, err := j.GenerateWith(rec.observe, in...)
	sameResult(t, j, in, fl, err)
	return rec, fl, err
}

// sameResult checks that fl and err are what j.Generate(in...) returns.
func sameResult[I any](t *testing.T, j jenny.Jenny[I], in []I, fl jenny.Files, err error) {
	t.Helper()
	wantFl, wantErr := j.Generate(in...)
	if diff := cmp.Diff(result(wantFl), result(fl)); diff != "" {
		t.Errorf("GenerateWith's Files differ from Generate's (-Generate +GenerateWith):\n%s", diff)
	}
	if (wantErr == nil) != (err == nil) {
		t.Fatalf("GenerateWith's error is %v, Generate's is %v", err, wantErr)
	}
	if err == nil {
		return
	}
	if diff := cmp.Diff(sortedErr(wantErr), sortedErr(err)); diff != "" {
		t.Errorf("GenerateWith's error differs from Generate's (-Generate +GenerateWith):\n%s", diff)
	}
}

// result returns, in order, each File's path, From, kind and rendered
// content, as describe does, and "<nil>" for a nil File.
func result(fl jenny.Files) []string {
	out := make([]string, len(fl))
	for i, f := range fl {
		if jenny.IsNil(f) {
			out[i] = "<nil>"
			continue
		}
		data, err := f.Render()
		out[i] = fmt.Sprintf("%s (%s) %T %q %v", f.Path(), f.FromString(), f, data, err)
	}
	return out
}

// sortedErr is err's message with the errors each joined error joins in
// sorted order. Files.Validate reports path collisions in map order, so the
// errors it joins come in any order.
func sortedErr(err error) string {
	msg := err.Error()
	switch u := err.(type) { //nolint:errorlint // walking the tree, one error at a time
	case interface{ Unwrap() []error }:
		errs := u.Unwrap()
		parts := make([]string, len(errs))
		for i, e := range errs {
			parts[i] = sortedErr(e)
		}
		slices.Sort(parts)
		return strings.Join(parts, "\n")
	case interface{ Unwrap() error }:
		if inner := u.Unwrap(); inner != nil {
			return strings.Replace(msg, inner.Error(), sortedErr(inner), 1)
		}
	}
	return msg
}

// failing returns errBoom if any of ts is named "fail".
func failing(ts ...Type) error {
	for _, t := range ts {
		if t.Name == "fail" {
			return errBoom
		}
	}
	return nil
}

// groupsFailing returns errBoom if any of gs is named "fail".
func groupsFailing(gs ...Group) error {
	for _, g := range gs {
		if g.Name == "fail" {
			return errBoom
		}
	}
	return nil
}

// intoGen moves a File under gen/.
func intoGen(f jenny.File) (jenny.File, error) { return jenny.Move(f, path.Join("gen", f.Path())), nil }

func TestKindString(t *testing.T) {
	for k, want := range map[jenny.Kind]string{
		jenny.Generator: "generator",
		jenny.Adapter:   "adapter",
		jenny.Mapper:    "mapper",
		jenny.Check:     "check",
		jenny.Kind(9):   "Kind(9)",
	} {
		if got := k.String(); got != want {
			t.Errorf("Kind(%d).String() = %q, want %q", int(k), got, want)
		}
	}
}

// Each generator func call is reported with the inputs it was given, the
// Files jenny stamped, and the error as the func returned it. Each func
// returns a File for "fail" along with its error, which jenny doesn't go on
// with. A path that isn't relative fails New's check.
func TestGenerateWithGenerator(t *testing.T) {
	file := func(t Type, ext string) jenny.File { return jenny.NewFile(t.Name+"."+ext, nil) }
	names := func(ts []Type) string {
		ss := make([]string, len(ts))
		for i, t := range ts {
			ss[i] = t.Name
		}
		return strings.Join(ss, "+")
	}
	arities := map[string]struct {
		j                  jenny.Jenny[Type]
		ok, fails, invalid []string
	}{
		"o2o": {
			ty.New("O2O", func(t Type) (jenny.File, error) { return file(t, "o2o"), failing(t) }),
			[]string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"generator O2O in=[b] files=[b.o2o (O2O)]",
				"mapper intoGen in=[a.o2o (O2O)] files=[gen/a.o2o (O2O)]",
				"mapper intoGen in=[b.o2o (O2O)] files=[gen/b.o2o (O2O)]",
			},
			[]string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"generator O2O in=[fail] err=boom",
			},
			[]string{
				"generator O2O in=[/abs] files=[/abs.o2o (O2O)]",
				"check O2O err=/abs.o2o: File paths must be relative",
			},
		},
		"o2m": {
			ty.New("O2M", func(t Type) (jenny.Files, error) {
				return jenny.Files{file(t, "o2m.1"), file(t, "o2m.2")}, failing(t)
			}),
			[]string{
				"generator O2M in=[a] files=[a.o2m.1 (O2M), a.o2m.2 (O2M)]",
				"generator O2M in=[b] files=[b.o2m.1 (O2M), b.o2m.2 (O2M)]",
				"mapper intoGen in=[a.o2m.1 (O2M)] files=[gen/a.o2m.1 (O2M)]",
				"mapper intoGen in=[a.o2m.2 (O2M)] files=[gen/a.o2m.2 (O2M)]",
				"mapper intoGen in=[b.o2m.1 (O2M)] files=[gen/b.o2m.1 (O2M)]",
				"mapper intoGen in=[b.o2m.2 (O2M)] files=[gen/b.o2m.2 (O2M)]",
			},
			[]string{
				"generator O2M in=[a] files=[a.o2m.1 (O2M), a.o2m.2 (O2M)]",
				"generator O2M in=[fail] err=boom",
			},
			[]string{
				"generator O2M in=[/abs] files=[/abs.o2m.1 (O2M), /abs.o2m.2 (O2M)]",
				"check O2M err=/abs.o2m.1: File paths must be relative\n/abs.o2m.2: File paths must be relative",
			},
		},
		"m2o": {
			ty.New("M2O", func(ts ...Type) (jenny.File, error) {
				return jenny.NewFile(names(ts)+".m2o", nil), failing(ts...)
			}),
			[]string{
				"generator M2O in=[a, b] files=[a+b.m2o (M2O)]",
				"mapper intoGen in=[a+b.m2o (M2O)] files=[gen/a+b.m2o (M2O)]",
			},
			[]string{
				"generator M2O in=[a, fail] err=boom",
			},
			[]string{
				"generator M2O in=[/abs] files=[/abs.m2o (M2O)]",
				"check M2O err=/abs.m2o: File paths must be relative",
			},
		},
		"m2m": {
			ty.New("M2M", func(ts ...Type) (jenny.Files, error) {
				fl := make(jenny.Files, len(ts))
				for i, t := range ts {
					fl[i] = file(t, "m2m")
				}
				return fl, failing(ts...)
			}),
			[]string{
				"generator M2M in=[a, b] files=[a.m2m (M2M), b.m2m (M2M)]",
				"mapper intoGen in=[a.m2m (M2M)] files=[gen/a.m2m (M2M)]",
				"mapper intoGen in=[b.m2m (M2M)] files=[gen/b.m2m (M2M)]",
			},
			[]string{
				"generator M2M in=[a, fail] err=boom",
			},
			[]string{
				"generator M2M in=[/abs] files=[/abs.m2m (M2M)]",
				"check M2M err=/abs.m2m: File paths must be relative",
			},
		},
	}
	for name, tt := range arities {
		t.Run(name, func(t *testing.T) {
			for _, run := range []struct {
				j    jenny.Jenny[Type]
				in   []Type
				want []string
			}{
				{tt.j.Map(intoGen), ab, tt.ok},
				{tt.j, []Type{{Name: "a"}, {Name: "fail"}}, tt.fails},
				{tt.j, []Type{{Name: "/abs"}}, tt.invalid},
			} {
				rec, _, err := observed(t, run.j, run.in...)
				if diff := cmp.Diff(run.want, rec.lines()); diff != "" {
					t.Errorf("calls on %v (-want +got):\n%s", run.in, diff)
				}
				errsLabeled(t, rec, err)
			}
		})
	}
}

// errsIn checks that each error reported is in GenerateWith's error, err.
func errsIn(t *testing.T, rec *recorder, err error) {
	t.Helper()
	for _, c := range rec.calls {
		if c.Err != nil && !errors.Is(err, c.Err) {
			t.Errorf("%s: %v is not in GenerateWith's error %v", callLine(c), c.Err, err)
		}
	}
}

// errsLabeled checks that each error reported is in GenerateWith's error,
// err, and that err isn't the error as reported, which jenny labels.
func errsLabeled(t *testing.T, rec *recorder, err error) {
	t.Helper()
	errsIn(t, rec, err)
	for _, c := range rec.calls {
		if c.Err != nil && err != nil && err.Error() == c.Err.Error() {
			t.Errorf("%s: GenerateWith's error is the error as reported, unlabeled", callLine(c))
		}
	}
}

// The Files a Generator Call holds are its own: changing the slice
// GenerateWith returns doesn't change them.
func TestGenerateWithGeneratorFilesAreFresh(t *testing.T) {
	rec := new(recorder)
	fl, err := ty.New("M2M", m2m).GenerateWith(rec.observe, ab...)
	if err != nil {
		t.Fatal(err)
	}
	fl[0] = jenny.NewFile("changed", nil)
	if diff := cmp.Diff([]string{"generator M2M in=[a, b] files=[a.m2m (M2M), b.m2m (M2M)]"}, rec.lines()); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func typePtrs(ts []Type) []*Type {
	out := make([]*Type, len(ts))
	for i := range ts {
		out[i] = &ts[i]
	}
	return out
}

// firstType adapts a Group to its first Type, or nil if it has none.
func firstType(g Group) (*Type, error) {
	if len(g.Types) == 0 {
		return nil, groupsFailing(g)
	}
	return &g.Types[0], groupsFailing(g)
}

// eachType adapts a Group to its Types, and a nil after them.
func eachType(g Group) ([]*Type, error) {
	return append(typePtrs(g.Types), nil), groupsFailing(g)
}

// joinGroups adapts Groups to one Type named for all of them.
func joinGroups(gs ...Group) (*Type, error) {
	names := make([]string, len(gs))
	for i, g := range gs {
		names[i] = g.Name
	}
	return &Type{Name: strings.Join(names, "+")}, groupsFailing(gs...)
}

// everyType adapts Groups to all their Types, and a nil after them.
func everyType(gs ...Group) ([]*Type, error) {
	var out []*Type
	for _, g := range gs {
		out = append(out, typePtrs(g.Types)...)
	}
	return append(out, nil), groupsFailing(gs...)
}

// Each adapter func call is reported with the inputs it was given and the As
// it returned, nil As included, or the error as it returned it, before the
// pipeline it feeds runs.
func TestGenerateWithAdapter(t *testing.T) {
	pt := jenny.For[*Type]()
	sub := pt.New("Names", func(ts ...*Type) (jenny.File, error) {
		names := make([]string, len(ts))
		for i, t := range ts {
			names[i] = t.Name
		}
		return jenny.NewFile(strings.Join(names, ",")+".txt", nil), nil
	})
	none := Group{Name: "none"}
	fail := Group{Name: "fail", Types: []Type{{Name: "x"}}}

	tests := map[string]struct {
		j         jenny.Jenny[Group]
		ok, fails []string
	}{
		"one to one": {
			gr.Adapt(firstType, sub),
			[]string{
				"adapter firstType in=[g1] out=[a]",
				"generator Names in=[a] files=[a.txt (Names)]",
				"adapter firstType in=[g2] out=[c]",
				"generator Names in=[c] files=[c.txt (Names)]",
				"adapter firstType in=[none] out=[nil]",
			},
			[]string{
				"adapter firstType in=[g1] out=[a]",
				"generator Names in=[a] files=[a.txt (Names)]",
				"adapter firstType in=[fail] err=boom",
			},
		},
		"one to many": {
			gr.Adapt(eachType, sub),
			[]string{
				"adapter eachType in=[g1] out=[a, b, nil]",
				"generator Names in=[a, b] files=[a,b.txt (Names)]",
				"adapter eachType in=[g2] out=[c, nil]",
				"generator Names in=[c] files=[c.txt (Names)]",
				"adapter eachType in=[none] out=[nil]",
			},
			[]string{
				"adapter eachType in=[g1] out=[a, b, nil]",
				"generator Names in=[a, b] files=[a,b.txt (Names)]",
				"adapter eachType in=[fail] err=boom",
			},
		},
		"many to one": {
			gr.Adapt(joinGroups, sub),
			[]string{
				"adapter joinGroups in=[g1, g2, none] out=[g1+g2+none]",
				"generator Names in=[g1+g2+none] files=[g1+g2+none.txt (Names)]",
			},
			[]string{
				"adapter joinGroups in=[g1, fail] err=boom",
			},
		},
		"many to many": {
			gr.Adapt(everyType, sub),
			[]string{
				"adapter everyType in=[g1, g2, none] out=[a, b, c, nil]",
				"generator Names in=[a, b, c] files=[a,b,c.txt (Names)]",
			},
			[]string{
				"adapter everyType in=[g1, fail] err=boom",
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			for _, run := range []struct {
				in   []Group
				want []string
			}{
				{append(groups[:2:2], none), tt.ok},
				{[]Group{groups[0], fail}, tt.fails},
			} {
				rec, _, err := observed(t, tt.j, run.in...)
				if diff := cmp.Diff(run.want, rec.lines()); diff != "" {
					t.Errorf("calls (-want +got):\n%s", diff)
				}
				errsLabeled(t, rec, err)
			}
		})
	}

	// An adapter that's a func literal is named for where it's declared.
	literal, line := gr.Adapt(func(g Group) ([]Type, error) { return g.Types, nil }, ty.New("M2O", m2o)), thisLine()
	rec, _, _ := observed(t, literal, groups[0])
	want := []string{
		fmt.Sprintf("adapter func@observe_test.go:%d in=[g1] out=[a, b]", line),
		"generator M2O in=[a, b] files=[index.m2o (M2O)]",
	}
	if diff := cmp.Diff(want, rec.lines()); diff != "" {
		t.Errorf("func literal (-want +got):\n%s", diff)
	}
}

// Each FileMapper call is reported with the File it was given and the File it
// returned, as jenny goes on with it, or the error as it returned it. A nil
// File fails Map's check.
func TestGenerateWithMapper(t *testing.T) {
	o := ty.New("O2O", o2o)
	upper := jenny.BytesMapper(func(_ jenny.File, b []byte) ([]byte, error) { return []byte(strings.ToUpper(string(b))), nil })
	method, methodLine := o.Map(upper), thisLine()
	function, functionLine := jenny.Map(upper, o), thisLine()
	failsOnB := func(f jenny.File) (jenny.File, error) {
		if f.Path() == "b.o2o" {
			return f, errBoom
		}
		return f, nil
	}
	pointer := func(f jenny.File) (jenny.File, error) {
		b := jenny.NewFile("p/"+f.Path(), nil, f.From()...)
		return &b, nil
	}
	toPointer, toPointerLine := o.Map(pointer), thisLine()

	tests := map[string]struct {
		j    jenny.Jenny[Type]
		want []string
	}{
		"named": {o.Map(intoGen), []string{
			"generator O2O in=[a] files=[a.o2o (O2O)]",
			"mapper intoGen in=[a.o2o (O2O)] files=[gen/a.o2o (O2O)]",
		}},
		"BytesMapper, by Jenny.Map": {method, []string{
			"generator O2O in=[a] files=[a.o2o (O2O)]",
			fmt.Sprintf("mapper @observe_test.go:%d in=[a.o2o (O2O)] files=[a.o2o (O2O)]", methodLine),
		}},
		"BytesMapper, by Map": {function, []string{
			"generator O2O in=[a] files=[a.o2o (O2O)]",
			fmt.Sprintf("mapper @observe_test.go:%d in=[a.o2o (O2O)] files=[a.o2o (O2O)]", functionLine),
		}},
		"pointer": {toPointer.Map(intoGen), []string{
			"generator O2O in=[a] files=[a.o2o (O2O)]",
			fmt.Sprintf("mapper @observe_test.go:%d in=[a.o2o (O2O)] files=[p/a.o2o (O2O)]", toPointerLine),
			"mapper intoGen in=[p/a.o2o (O2O)] files=[gen/p/a.o2o (O2O)]",
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec, _, _ := observed(t, tt.j, ab[0])
			if diff := cmp.Diff(tt.want, rec.lines()); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}

	// The File returned is reported as jenny goes on with it: a pointer
	// becomes the value it points to.
	rec, _, _ := observed(t, toPointer, ab[0])
	if len(rec.calls) != 2 || len(rec.calls[1].Files) != 1 {
		t.Fatalf("calls are %q, want a generator's and a mapper's with one File", rec.lines())
	}
	if got := fmt.Sprintf("%T", rec.calls[1].Files[0]); got != "jenny.Bytes" {
		t.Errorf("a pointer returned is reported as a %s, want jenny.Bytes", got)
	}
	// The content is the File's after the mapper.
	rec, _, _ = observed(t, method, ab[0])
	if len(rec.calls) != 2 {
		t.Fatalf("calls are %q, want a generator's and a mapper's", rec.lines())
	}
	if got := contents(rec.calls[1].Files)["a.o2o"]; got != "A" {
		t.Errorf("mapper's File has content %q, want %q", got, "A")
	}
	// A mapper that returns new content leaves what an earlier Call holds as
	// it was.
	if got := contents(rec.calls[0].Files)["a.o2o"]; got != "a" {
		t.Errorf("generator's File has content %q after the mapper, want %q", got, "a")
	}

	t.Run("error", func(t *testing.T) {
		j, line := o.Map(failsOnB), thisLine()
		rec, _, err := observed(t, j, ab...)
		want := []string{
			"generator O2O in=[a] files=[a.o2o (O2O)]",
			"generator O2O in=[b] files=[b.o2o (O2O)]",
			fmt.Sprintf("mapper @observe_test.go:%d in=[a.o2o (O2O)] files=[a.o2o (O2O)]", line),
			fmt.Sprintf("mapper @observe_test.go:%d in=[b.o2o (O2O)] err=boom", line),
		}
		if diff := cmp.Diff(want, rec.lines()); diff != "" {
			t.Errorf("(-want +got):\n%s", diff)
		}
		errsLabeled(t, rec, err)
	})

	for name, fm := range map[string]jenny.FileMapper{
		"nil":    func(jenny.File) (jenny.File, error) { return nil, nil },
		"*Bytes": func(jenny.File) (jenny.File, error) { return maybe("x", false), nil },
	} {
		t.Run("returns "+name, func(t *testing.T) {
			j, line := o.Map(fm), thisLine()
			rec, _, err := observed(t, j, ab[0])
			want := []string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				fmt.Sprintf("mapper @observe_test.go:%d in=[a.o2o (O2O)]", line),
				"check Map err=postprocessing of a.o2o from O2O returned a nil File",
			}
			if diff := cmp.Diff(want, rec.lines()); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
			errsIn(t, rec, err)
		})
	}
}

// A failed check of jenny's own is reported after the calls whose results
// failed it, named for the operation that checked, with the failure as Err.
func TestGenerateWithChecks(t *testing.T) {
	o := ty.New("O2O", o2o)
	badDir := func(t Type) string {
		if t.Name == "b" {
			return "/abs"
		}
		return dirOf(t)
	}
	// Other collides with O2O at one path, since Files.Validate reports
	// collisions at several paths in map order.
	other := ty.New("Other", func(...Type) (jenny.File, error) { return jenny.NewFile("a.o2o", nil), nil })
	adapted, adaptedLine := ty.Adapt(func(t Type) (Type, error) { return t, nil }, o, other), thisLine()
	same, sameLine := o.Map(func(f jenny.File) (jenny.File, error) { return jenny.Move(f, "same"), nil }), thisLine()
	tests := map[string]struct {
		j    jenny.Jenny[Type]
		want []string
	}{
		"New": {
			ty.New("Nil", func(Type) (jenny.Files, error) { return jenny.Files{nil}, nil }),
			[]string{
				"generator Nil in=[a] files=[<nil>]",
				"generator Nil in=[b] files=[<nil>]",
				"check Nil err=nil File not allowed within Files slice\nnil File not allowed within Files slice",
			},
		},
		"Pipeline": {
			jenny.Pipeline(o, other),
			[]string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"generator O2O in=[b] files=[b.o2o (O2O)]",
				"generator Other in=[a, b] files=[a.o2o (Other)]",
				"check Pipeline err=multiple files at path a.o2o from jennies: 'O2O', 'Other'",
			},
		},
		// Adapt runs its jennies as a Pipeline.
		"Pipeline in Adapt": {
			adapted,
			[]string{
				fmt.Sprintf("adapter func@observe_test.go:%d in=[a] out=[a]", adaptedLine),
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"generator Other in=[a] files=[a.o2o (Other)]",
				"check Pipeline err=multiple files at path a.o2o from jennies: 'O2O', 'Other'",
				fmt.Sprintf("adapter func@observe_test.go:%d in=[b] out=[b]", adaptedLine),
				"generator O2O in=[b] files=[b.o2o (O2O)]",
				"generator Other in=[b] files=[a.o2o (Other)]",
			},
		},
		"Prefix": {
			o.Prefix("/abs"),
			[]string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"generator O2O in=[b] files=[b.o2o (O2O)]",
				"check Prefix err=/abs/a.o2o: File paths must be relative\n/abs/b.o2o: File paths must be relative",
			},
		},
		"Map": {
			same,
			[]string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"generator O2O in=[b] files=[b.o2o (O2O)]",
				fmt.Sprintf("mapper @observe_test.go:%d in=[a.o2o (O2O)] files=[same (O2O)]", sameLine),
				fmt.Sprintf("mapper @observe_test.go:%d in=[b.o2o (O2O)] files=[same (O2O)]", sameLine),
				"check Map err=multiple files at path same from jennies: 'O2O', 'O2O'",
			},
		},
		"PrefixBy": {
			ty.PrefixBy(func(Type) string { return "same" }, ty.New("M2O", m2o)),
			[]string{
				"generator M2O in=[a] files=[index.m2o (M2O)]",
				"generator M2O in=[b] files=[index.m2o (M2O)]",
				"check PrefixBy err=multiple files at path same/index.m2o from jennies: 'M2O', 'M2O'",
			},
		},
		// The input whose directory fails is reported with the failure.
		"PrefixBy directory": {
			ty.PrefixBy(badDir, o),
			[]string{
				"generator O2O in=[a] files=[a.o2o (O2O)]",
				"check PrefixBy in=[b] err=/abs: File paths must be relative",
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec, _, err := observed(t, tt.j, ab...)
			if diff := cmp.Diff(tt.want, rec.lines()); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
			if err == nil {
				t.Fatal("GenerateWith succeeded")
			}
			// Only New's check and PrefixBy's directory check are labeled
			// where they're made. The rest are in GenerateWith's error as
			// they are, or labeled with an input by a single-input Adapt,
			// and errors.Is finds them either way.
			errsIn(t, rec, err)
		})
	}

	// Checks that pass aren't reported.
	rec, _, _ := observed(t, jenny.Prefix("p", o, ty.PrefixBy(dirOf, o).Map(intoGen)), ab...)
	for _, c := range rec.calls {
		if c.Kind == jenny.Check {
			t.Errorf("a passing check was reported: %s", callLine(c))
		}
	}
}

func groupDoc(g Group) (jenny.File, error) { return jenny.NewFile(g.Name+".md", nil), nil }

// Calls are reported in the order they're made, through every operation:
// each operation passes the observer on to the jennies it runs.
func TestGenerateWithOrder(t *testing.T) {
	j := jenny.Map(intoGen,
		gr.New("Docs", groupDoc),
		gr.PrefixBy(func(g Group) string { return g.Name },
			gr.Adapt(groupTypes,
				ty.New("O2O", o2o).Prefix("t"),
				ty.New("M2O", m2o),
			),
		),
	)
	rec, _, err := observed(t, j, groups...)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"generator Docs in=[g1] files=[g1.md (Docs)]",
		"generator Docs in=[g2] files=[g2.md (Docs)]",
		"adapter groupTypes in=[g1] out=[a, b]",
		"generator O2O in=[a] files=[a.o2o (O2O)]",
		"generator O2O in=[b] files=[b.o2o (O2O)]",
		"generator M2O in=[a, b] files=[index.m2o (M2O)]",
		"adapter groupTypes in=[g2] out=[c]",
		"generator O2O in=[c] files=[c.o2o (O2O)]",
		"generator M2O in=[c] files=[index.m2o (M2O)]",
		"mapper intoGen in=[g1.md (Docs)] files=[gen/g1.md (Docs)]",
		"mapper intoGen in=[g2.md (Docs)] files=[gen/g2.md (Docs)]",
		"mapper intoGen in=[g1/t/a.o2o (O2O)] files=[gen/g1/t/a.o2o (O2O)]",
		"mapper intoGen in=[g1/t/b.o2o (O2O)] files=[gen/g1/t/b.o2o (O2O)]",
		"mapper intoGen in=[g1/index.m2o (M2O)] files=[gen/g1/index.m2o (M2O)]",
		"mapper intoGen in=[g2/t/c.o2o (O2O)] files=[gen/g2/t/c.o2o (O2O)]",
		"mapper intoGen in=[g2/index.m2o (M2O)] files=[gen/g2/index.m2o (M2O)]",
	}
	if diff := cmp.Diff(want, rec.lines()); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

// Each call is reported as it returns, before the next call is made.
func TestGenerateWithReportsAsCallsReturn(t *testing.T) {
	var log []string
	gen := func(t Type) (jenny.File, error) {
		log = append(log, "called "+t.Name)
		return o2o(t)
	}
	adapt := func(g Group) ([]Type, error) {
		log = append(log, "called "+g.Name)
		return g.Types, nil
	}
	mapper := func(f jenny.File) (jenny.File, error) {
		log = append(log, "called "+f.Path())
		return f, nil
	}
	j := gr.Adapt(adapt, ty.New("O2O", gen).Map(mapper))
	if _, err := j.GenerateWith(func(c jenny.Call) { log = append(log, c.Kind.String()) }, groups...); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"called g1", "adapter",
		"called a", "generator",
		"called b", "generator",
		"called a.o2o", "mapper",
		"called b.o2o", "mapper",
		"called g2", "adapter",
		"called c", "generator",
		"called c.o2o", "mapper",
	}
	if diff := cmp.Diff(want, log); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

// A nil observer is Generate: every operation, every check that fails
// included, runs without calling one.
func TestGenerateWithNilObserver(t *testing.T) {
	o := ty.New("O2O", o2o)
	var zero jenny.Jenny[Type]
	tests := map[string]jenny.Jenny[Type]{
		"ok": jenny.Map(intoGen,
			o.Prefix("p"),
			ty.PrefixBy(dirOf, ty.Adapt(func(t Type) (Type, error) { return t, nil }, ty.New("M2M", m2m))),
		),
		"generator error":  ty.New("Fails", func(Type) (jenny.File, error) { return nil, errBoom }),
		"adapter error":    ty.Adapt(func(Type) (Type, error) { return Type{}, errBoom }, o),
		"mapper error":     o.Map(func(jenny.File) (jenny.File, error) { return nil, errBoom }),
		"New check":        ty.New("Nil", func(Type) (jenny.Files, error) { return jenny.Files{nil}, nil }),
		"Pipeline check":   jenny.Pipeline(o, o),
		"Prefix check":     o.Prefix("/abs"),
		"Map check":        o.Map(func(f jenny.File) (jenny.File, error) { return jenny.Move(f, "same"), nil }),
		"Map nil File":     o.Map(func(jenny.File) (jenny.File, error) { return nil, nil }),
		"PrefixBy check":   ty.PrefixBy(func(Type) string { return "" }, ty.New("M2O", m2o)),
		"PrefixBy dir":     ty.PrefixBy(func(Type) string { return "/abs" }, o),
		"zero Jenny":       zero,
		"zero in Pipeline": jenny.Pipeline(zero, o),
	}
	for name, j := range tests {
		t.Run(name, func(t *testing.T) {
			fl, err := j.GenerateWith(nil, ab...)
			sameResult(t, j, ab, fl, err)
		})
	}
}

// Nothing is reported when nothing is called.
func TestGenerateWithNothingCalled(t *testing.T) {
	var zero jenny.Jenny[Type]
	rec, _, _ := observed(t, zero, ab...)
	if len(rec.calls) != 0 {
		t.Errorf("a zero Jenny reported %q", rec.lines())
	}
	rec, _, _ = observed(t, jenny.Pipeline(ty.New("O2O", o2o), ty.New("M2O", m2o)))
	if len(rec.calls) != 0 {
		t.Errorf("a jenny given no inputs reported %q", rec.lines())
	}
}

// A panic in the observer propagates out of GenerateWith.
func TestGenerateWithObserverPanics(t *testing.T) {
	type sentinel struct{}
	defer func() {
		if r := recover(); r != (sentinel{}) {
			t.Errorf("recovered %v, want the observer's panic", r)
		}
	}()
	_, _ = ty.New("O2O", o2o).GenerateWith(func(jenny.Call) { panic(sentinel{}) }, ab...)
	t.Error("GenerateWith returned")
}

// A wrapper given to With is observed as the jenny it returns: through
// jenny's operations, as the repo's own wrappers are built, and not inside a
// generator func that calls Generate.
func TestGenerateWithWith(t *testing.T) {
	o := ty.New("O2O", o2o)
	composes := func(j jenny.Jenny[Type]) jenny.Jenny[Type] { return ty.PrefixBy(dirOf, j.Map(intoGen)) }
	hides := func(j jenny.Jenny[Type]) jenny.Jenny[Type] { return ty.New("Hides", j.Generate) }

	rec, _, _ := observed(t, o.With(composes), ab...)
	want := []string{
		"generator O2O in=[a] files=[a.o2o (O2O)]",
		"mapper intoGen in=[a.o2o (O2O)] files=[gen/a.o2o (O2O)]",
		"generator O2O in=[b] files=[b.o2o (O2O)]",
		"mapper intoGen in=[b.o2o (O2O)] files=[gen/b.o2o (O2O)]",
	}
	if diff := cmp.Diff(want, rec.lines()); diff != "" {
		t.Errorf("composing wrapper (-want +got):\n%s", diff)
	}

	rec, _, _ = observed(t, o.With(hides), ab...)
	want = []string{"generator Hides in=[a, b] files=[a.o2o (Hides:O2O), b.o2o (Hides:O2O)]"}
	if diff := cmp.Diff(want, rec.lines()); diff != "" {
		t.Errorf("wrapper calling Generate (-want +got):\n%s", diff)
	}
}

// A recording observer changes nothing GenerateWith returns, run over the
// pipelines of the repo's examples, as each example builds them, on their
// inputs and on inputs that fail.
func TestGenerateWithChangesNoResult(t *testing.T) {
	invoice := Resource{Name: "invoice", Fields: []Field{{"total", "decimal"}}}
	clash := []Resource{resources[0], {Name: "PLAYLIST", Versions: []int{1}}}
	readme := jenny.Map(header,
		jenny.Prefix("pkg/api",
			api.New("GoTypes", goType),
			api.New("Routes", routes),
		).Map(gofmt),
		api.Adapt(versions,
			ver.New("TSPaths", tsPaths),
			ver.New("TSIndex", tsIndex),
		).Prefix("web/src/api"),
	)
	readmePrefixBy := api.PrefixBy(func(r Resource) string { return r.Name },
		api.Adapt(versions,
			ver.New("TSPaths", tsVersionFile),
			ver.New("TSIndex", tsIndexFile),
		),
	).Prefix("web/src/api")
	readmeClash := jenny.Pipeline(
		api.New("GoTypes", goType),
		api.New("Bundle", func(...Resource) (jenny.File, error) { return jenny.NewFile("playlist.go", nil), nil }),
	)
	trees := jenny.Pipeline(
		api.New("GoTypes", goTypeTree),
		api.Adapt(versions, ver.New("TSPaths", tsPathsTree)),
	).Map(jenny.TreeMapper(astHeader)).Map(jenny.TreeMapper(tsHeader))
	mixed := jenny.Map(goHeader,
		api.New("GoTypes", goTypeTree),
		api.New("Routes", routes),
	)
	for name, tc := range map[string]struct {
		j  jenny.Jenny[Resource]
		in []Resource
	}{
		"Example_readme":                   {readme, resources},
		"Example_readme, failing":          {readme, append(resources, invoice)},
		"Example_readme, clashing":         {readme, clash},
		"Example_readmePrefixBy":           {readmePrefixBy, resources},
		"Example_readmePrefixBy, clashing": {readmePrefixBy, clash},
		"Example_readmePipeline":           {readmeClash, resources},
		"ExampleTreeMapper_typeScript":     {trees, resources},
		"ExampleFileMapper":                {mixed, append(resources, invoice)},
	} {
		t.Run(name, func(t *testing.T) {
			if rec, _, _ := observed(t, tc.j, tc.in...); len(rec.calls) == 0 {
				t.Error("nothing was reported")
			}
		})
	}

	lin := jenny.For[Lineage](jenny.InputName(func(l Lineage) string { return l.Name }))
	sch := jenny.For[Schema](jenny.InputName(versionDir))
	placed := jenny.For[placedSchema](jenny.InputName(func(p placedSchema) string { return p.Dir }))
	lineagePrefixBy := lin.PrefixBy(func(l Lineage) string { return l.Name },
		lin.Adapt(schemasOf,
			sch.PrefixBy(versionDir, sch.New("GoTypes", schemaGoTypes)),
		),
	).Map(goPackageFromDir)
	for name, j := range map[string]jenny.Jenny[Lineage]{
		"Example_lineagePrefixBy": lineagePrefixBy,
		"Example_lineageAdapt":    lin.Adapt(placeSchemas, placed.New("GoTypes", placedGoTypes)),
	} {
		t.Run(name, func(t *testing.T) {
			if rec, _, _ := observed(t, j, append(lineages, lineages...)...); len(rec.calls) == 0 {
				t.Error("nothing was reported")
			}
		})
	}

	t.Run("Example", func(t *testing.T) {
		kind := jenny.For[Kind](jenny.InputName(func(k Kind) string { return k.MachineName }))
		sfg := jenny.For[SchemaForGen]()
		coreKindsGen := jenny.Map(slashHeader("kinds/gen.go"),
			kind.New("GoTypes", goTypes).Prefix("pkg/kinds"),
			kind.New("BaseCoreRegistry", baseRegistry).Prefix("pkg/registry/corekind"),
			kind.Adapt(latestMajorsOrX,
				sfg.New("TSTypes", tsTypes),
			).Prefix("packages/grafana-schema/src/raw"),
			kind.New("TSVeneerIndex", tsVeneerIndex).Prefix("packages/grafana-schema/src"),
		)
		kinds := []Kind{
			{MachineName: "dashboard", Stable: true, Majors: []int{0, 1}},
			{MachineName: "playlist"},
		}
		for _, in := range [][]Kind{kinds, append(kinds, kinds[1])} {
			if rec, _, _ := observed(t, coreKindsGen, in...); len(rec.calls) == 0 {
				t.Error("nothing was reported")
			}
		}
	})

	t.Run("ExampleJenny_With", func(t *testing.T) {
		testsApart := func(j jenny.Jenny[string]) jenny.Jenny[string] {
			return j.Map(func(f jenny.File) (jenny.File, error) {
				if strings.HasSuffix(f.Path(), "_test.go") {
					return jenny.Move(f, path.Join("tests", f.Path())), nil
				}
				return f, nil
			})
		}
		j := jenny.For[string]().New("Go", func(s string) (jenny.Files, error) {
			return jenny.Files{jenny.NewFile(s+".go", nil), jenny.NewFile(s+"_test.go", nil)}, nil
		})
		if rec, _, _ := observed(t, j.With(testsApart).Prefix("gen"), "user", "User"); len(rec.calls) == 0 {
			t.Error("nothing was reported")
		}
	})
}
