package ir

import (
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
)

func registerRuntimeBuiltins(compiler *Compiler) {
	registerActor[runtime.GetRuntimeInfo](compiler, "GetRuntimeInfo", allow())
	registerActor[runtime.ListFrames](compiler, "ListFrames", allow("runId"))
	registerActor[runtime.GetOneShared](compiler, "GetOneShared", allow("key"))
	registerActor[runtime.GetShared](compiler, "GetShared", allow("keys"))
	registerActor[runtime.SetShared](compiler, "SetShared", allow("key", "value"))
	registerActor[runtime.DeleteShared](compiler, "DeleteShared", allow("keys"))
	registerActor[runtime.GetCargo](compiler, "GetCargo", allow("key"))
	registerActor[runtime.GetCargos](compiler, "GetCargos", allow("keys"))
	registerActor[runtime.SetCargo](compiler, "SetCargo", allow("key", "value"))
	registerActor[runtime.SetFrameName](compiler, "SetFrameName", allow("name"))
	registerActor[runtime.SetFrameDes](compiler, "SetFrameDes", allow("des"))
	registerActor[runtime.SetFrameMark](compiler, "SetFrameMark", allow("mark"))
	registerActor[runtime.GetPromise](compiler, "GetPromise", allow("name"))
	registerActor[runtime.GetPromises](compiler, "GetPromises", allow("names"))
	registerActor[runtime.MailFromObject](compiler, "MailFromObject", allow("object"))
	registerActor[runtime.ObjectFromMail](compiler, "ObjectFromMail", allow("mail"))
	registerActor[runtime.MailsFromObjects](compiler, "MailsFromObjects", allow("objects"))
	registerActor[runtime.ObjectsFromMails](compiler, "ObjectsFromMails", allow("mails"))
	registerActor[runtime.PostMail](compiler, "PostMail", allow("runId", "frameId", "mails"))
	registerActor[runtime.TakeMails](compiler, "TakeMails", allow("types", "wait"))
	registerActor[runtime.Sleep](compiler, "Sleep", allow("duration"))
	registerActor[runtime.SleepUntil](compiler, "SleepUntil", allow("at"))
	registerActor[runtime.Suspend](compiler, "Suspend", allow())
	registerActor[runtime.EmitEvent](compiler, "EmitEvent", allow("name", "data"))
	registerActor[runtime.ListEventHistory](compiler, "ListEventHistory", allow())
	registerActor[graph.AcquireMutex](compiler, "AcquireMutex", allow("key", "frameLocal").nonBlank("key"))
	registerActor[graph.ReleaseMutex](compiler, "ReleaseMutex", allow("key", "frameLocal").nonBlank("key"))
}
