package evidence

import (
	"context"
	"log/slog"
)

// webCodes is the format's table for web pages: the error's type name, as the
// page sent it, to its code and cause.
var webCodes = map[string]struct {
	code  Code
	cause Cause
}{
	"Error":          {WebError, Own},
	"TypeError":      {WebTypeError, Own},
	"RangeError":     {WebRangeError, Own},
	"ReferenceError": {WebReferenceError, Own},
	"SyntaxError":    {WebSyntaxError, Own},
	"URIError":       {WebURIError, Own},
	"DOMException":   {WebDOMException, Unknown},
}

// Web writes the record of an error in a browser. typeName may be anything: it
// only picks the code. file and function go into the record, so the caller
// takes them from its own scripts and never from the page (weberrors); either
// may be blank.
func Web(ctx context.Context, typeName, file, function string, attrs ...any) {
	code, cause := WebOther, Unknown
	if known, ok := webCodes[typeName]; ok {
		code, cause = known.code, known.cause
	}
	if file == "" {
		// It may come from a browser extension.
		cause, function = Unknown, ""
	}
	emit(ctx, slog.LevelError, "an error in the browser", nil, group{
		kind: "error", surface: "web", code: code.name, cause: cause, file: file, function: function,
	}, attrs)
}
