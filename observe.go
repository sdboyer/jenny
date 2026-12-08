package jenny

import (
	"slices"
	"strconv"
)

// Kind says which part of a jenny made a [Call].
type Kind int

const (
	// Generator is a generator func, given to [Builder.New].
	Generator Kind = iota
	// Adapter is an adapter func, given to [Builder.Adapt].
	Adapter
	// Mapper is a [FileMapper], given to [Jenny.Map] or [Map].
	Mapper
	// Check is a check of jenny's own: the [Files.Validate] that [Builder.New],
	// [Pipeline], [Jenny.Prefix], [Jenny.Map] and [Builder.PrefixBy] apply to
	// what they make, PrefixBy's check of the directory it's given for an
	// input, and Map's check that a FileMapper didn't return a nil File.
	Check
)

// String returns the Kind's name in lower case, such as "generator".
func (k Kind) String() string {
	switch k {
	case Generator:
		return "generator"
	case Adapter:
		return "adapter"
	case Mapper:
		return "mapper"
	case Check:
		return "check"
	default:
		return "Kind(" + strconv.Itoa(int(k)) + ")"
	}
}

// A Call is one call a jenny made while generating, as [Jenny.GenerateWith]
// reports it when the call returns.
//
// What a Call holds depends on its Kind:
//
//   - Generator: one call of a generator func. In holds the inputs it was
//     given: one, for a func that takes one input and is called once per
//     input, or all of them, for a func that takes ...I. Files holds the Files
//     it returned, as jenny goes on with them: stamped with the jenny's name
//     (see [File.From]), with a pointer as the value it points to. A nil File
//     among them stays, as it does for jenny, which then fails New's check.
//   - Adapter: one call of an adapter func. In holds the inputs it was given,
//     as for a generator func, and Out the As it returned, nil As included.
//   - Mapper: one call of a [FileMapper], on one File. In holds the File it was
//     given, and Files the File it returned, as jenny goes on with it: a
//     pointer as the value it points to, and a nil File as no File at all.
//   - Check: a check of jenny's own that failed, with the failure as Err. For
//     PrefixBy's check of the directory it's given for an input, In holds that
//     input, which no other Call reports. A Check's Out and Files are empty.
//     Checks that pass aren't reported.
//
// The Err of a func's call is the error the func returned, before jenny names
// the jenny or the input in it, or adds to it in any other way. When it's set,
// Files and Out are empty: jenny goes on with nothing a func returns alongside
// an error.
//
// Name identifies what was called. A func is named as [Jenny.Mermaid] labels
// it without [DiagramDocs]:
//
//   - Generator: the name given to [Builder.New].
//   - Adapter: the adapter func's declared name, such as "versions", or
//     "T.M" for a method. A func literal has no name, so it's "func@" and the
//     file and line it's declared on, as in "func@gen.go:12".
//   - Mapper: the FileMapper's declared name. One that isn't a named func,
//     such as a FileMapper made by [BytesMapper] or [TreeMapper], is "@" and
//     the file and line of the Map call it was given to, as in "@gen.go:30".
//
// A Check is named for the operation that checked: the jenny's name for
// Builder.New's check of the Files its func returned, and otherwise
// "Pipeline", "Prefix", "Map" or "PrefixBy". [Prefix], [Map], [Builder.Adapt]
// and Builder.PrefixBy each run their jennies as a Pipeline, so two of those
// jennies that make a File at the same path fail a "Pipeline" check.
//
// In, Out and Files are fresh slices, which an observer may keep. The Files
// in them share their content with the run, as Files do throughout jenny: a
// FileMapper that changes a File's content in place, such as a [BytesMapper]
// func that writes to the data it's given, changes what earlier Calls hold
// too. A FileMapper that returns new content leaves them as they were.
type Call struct {
	Kind  Kind
	Name  string
	In    []any
	Out   []any
	Files Files
	Err   error
}

// GenerateWith is [Jenny.Generate], telling obs of each call the jenny makes
// as the call returns: each call of a generator func, an adapter func or a
// [FileMapper], and each check of jenny's own that fails. See [Call] for what
// each holds. GenerateWith(nil, in...) is Generate(in...).
//
// obs is called synchronously, on the goroutine running GenerateWith, in the
// order the calls are made. A [Check] is reported after the calls whose
// results it checked. [Builder.New] checks what its func returned for every
// input at once, so for a func that takes one input, its Check comes after
// the call for the last input. obs must not modify what a Call holds, and
// given one that doesn't, GenerateWith returns exactly what Generate returns.
// A panic in obs propagates.
//
// obs is told of the calls the jenny's composition makes, and of nothing that
// happens inside them. A generator func that calls another jenny's Generate
// runs that jenny unobserved, since generator funcs aren't given obs: obs is
// told of the generator func's call alone. A wrapper given to [Jenny.With] is
// observed as the jenny it returns. One that builds on its jenny with jenny's
// operations, such as Map, Prefix or [Builder.PrefixBy], is observed
// throughout. One that calls its jenny's Generate inside a generator func
// hides that jenny's calls.
func (j Jenny[I]) GenerateWith(obs func(Call), in ...I) (Files, error) {
	return j.gen(obs, in...)
}

// checked tells obs of err, a failure of a check of jenny's own that the
// operation called name made, and returns err.
func checked(obs func(Call), name string, err error) error {
	if err != nil && obs != nil {
		obs(Call{Kind: Check, Name: name, Err: err})
	}
	return err
}

// anys returns the elements of s as a fresh []any, or nil if s is empty.
func anys[T any](s []T) []any {
	if len(s) == 0 {
		return nil
	}
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// cloneFiles returns a copy of fl, or nil if it's empty.
func cloneFiles(fl Files) Files {
	if len(fl) == 0 {
		return nil
	}
	return slices.Clone(fl)
}
