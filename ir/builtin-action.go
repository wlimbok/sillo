package ir

import (
	"github.com/wlimbok/sillo/builtin/action"
)

func registerActionBuiltins(compiler *Compiler) {
	registerActor[action.HTTPRequest](compiler, "HTTPRequest", allow("method", "url", "headers", "body"))
	registerActor[action.Script](compiler, "Script", allow("language", "source", "dir").nonBlank("language", "source"))
	registerActor[action.Bash](compiler, "Bash", allow("command", "dir"))
	registerActor[action.FileRead](compiler, "FileRead", allow("path", "offset", "limit"))
	registerActor[action.FileWrite](compiler, "FileWrite", allow("path", "content", "encoding"))
	registerActor[action.FileEdit](compiler, "FileEdit", allow("path", "oldString", "newString", "replaceAll"))
}
