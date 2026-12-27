package tools

import "errors"

// Error kinds: tool.result's error_kind on a failed call, a short fixed vocabulary set where
// the error is made (never read back from its text), so the records can count errors by
// kind. A failed call whose error has no kind is KindOther.
const (
	KindMissingArg   = "missing_arg"   // a required argument left out
	KindBadArg       = "bad_arg"       // an argument of the wrong type or value
	KindBadPath      = "bad_path"      // a path the tools refuse (absolute, .., symlink, a directory, the root)
	KindNotFound     = "not_found"     // a path that does not exist
	KindNotAllowed   = "not_allowed"   // an edit outside the challenge's editable paths
	KindNoMatch      = "no_match"      // edit_file old_text not in the file
	KindMultiMatch   = "multi_match"   // edit_file old_text in the file more than once
	KindRepeatedEdit = "repeated_edit" // the loop guard refused an edit already made
	KindUnknownTool  = "unknown_tool"  // a tool the harness does not have
	KindTimeout      = "timeout"       // the test runner ran past its time limit
	KindTestError    = "test_error"    // the test runner wrote no report (a crash, a syntax error)
	KindEnv          = "env"           // the machine's own test setup failed (harness environment error)
	KindOther        = "other"
)

// KindError is an error with its kind; Arg names the missing argument of a KindMissingArg.
type KindError struct {
	Kind, Arg string
	Err       error
}

func (e *KindError) Error() string { return e.Err.Error() }
func (e *KindError) Unwrap() error { return e.Err }

// Kinded gives err a kind; a nil err stays nil.
func Kinded(kind string, err error) error {
	if err == nil {
		return nil
	}
	return &KindError{Kind: kind, Err: err}
}

// ErrorKind is a failed call's kind: the outermost KindError's, else KindOther. A nil
// error has no kind ("").
func ErrorKind(err error) string {
	if err == nil {
		return ""
	}
	var k *KindError
	if errors.As(err, &k) {
		return k.Kind
	}
	var m *missingArg
	if errors.As(err, &m) {
		return KindMissingArg
	}
	return KindOther
}

// MissingArgName is the required argument a KindMissingArg error names, else "".
func MissingArgName(err error) string {
	var k *KindError
	if errors.As(err, &k) && k.Kind == KindMissingArg {
		return k.Arg
	}
	var m *missingArg
	if errors.As(err, &m) {
		return m.key
	}
	return ""
}
