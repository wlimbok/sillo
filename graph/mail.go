package graph

import (
	"fmt"
	"slices"

	"github.com/wlimbok/sillo/internal/objects"
)

func (rt *runtime) postMail(t *task, runId, target string, mails ...Mail) error {
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if rt.State == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if t != nil && !rt.taskActive(t) {
		return errTaskInactive
	}
	if rt.Status != StatusRunning || rt.ctx != nil && rt.ctx.Err() != nil {
		return fmt.Errorf("runtime is not running")
	}
	targetRT, err := rt.runtimeByID(runId)
	if err != nil {
		return err
	}
	if targetRT != rt {
		targetRT.rwLock.Lock()
		defer targetRT.rwLock.Unlock()
	}
	return targetRT.appendMail(target, mails)
}

func (rt *runtime) appendMail(target string, mails []Mail) error {
	var fr *frame
	for _, candidate := range rt.State.Frames {
		if candidate == nil || target == "" || candidate.Name != target {
			continue
		}
		if fr != nil {
			return fmt.Errorf("frame name is ambiguous: %s", target)
		}
		fr = candidate
	}
	if fr == nil {
		fr = rt.frameById(target)
	}
	if fr == nil || fr.Status != StatusRunning {
		return fmt.Errorf("frame unavailable: %s", target)
	}
	if rt.State.Mails == nil {
		rt.State.Mails = make(map[string][]Mail)
	}
	rt.State.Mails[fr.Id] = append(rt.State.Mails[fr.Id], mails...)
	rt.wake()
	return nil
}

// takeMails 取走当前 frame 中 types 里的全部信。没有这些信且 wait 为 true 时，记下 types 并 idle。
// takeMails takes every mail of the given types from the frame. With no such mail and wait true, it records the types and goes idle.
// task 已撤销时不取信，也不 idle。超时后 actor 还在执行，不能把留给后续节点或重试的信删掉。
// A revoked task neither takes mail nor goes idle. After timeout the actor may still be running, and it must not delete mail left for a later node or a retry.
func (rt *runtime) takeMails(t *task, fr *frame, types []string, wait bool) []Mail {
	if rt == nil || fr == nil || t == nil {
		return nil
	}
	rt.rwLock.Lock()
	defer rt.rwLock.Unlock()
	if !rt.taskActive(t) {
		return nil
	}
	var taken, kept []Mail
	var consumed, consumedIDs []string
	if rt.State != nil {
		for _, mail := range rt.State.Mails[fr.Id] {
			if slices.Contains(types, mail.Type) {
				taken = append(taken, mail)
				consumedIDs = append(consumedIDs, mail.Id)
				if !slices.Contains(consumed, mail.Type) {
					consumed = append(consumed, mail.Type)
				}
				continue
			}
			kept = append(kept, mail)
		}
		if len(taken) > 0 {
			if len(kept) == 0 {
				delete(rt.State.Mails, fr.Id)
			} else {
				rt.State.Mails[fr.Id] = kept
			}
			rt.internalEvent(rt.buildTaskEvent(fr, t, Event{Name: TakeMailsEvent, Data: map[string]*objects.Value{
				"types": objects.NewValue(consumed),
				"ids":   objects.NewValue(consumedIDs),
			}}))
		}
	}
	if len(taken) > 0 || !wait || len(types) == 0 {
		t.MailNeeds = nil
		return taken
	}
	t.MailNeeds = slices.Clone(types)
	panic(idleSignal{})
}

// recallLobby 把邮箱里已经有其 MailNeeds 的 task 从 Lobby 放回 Tasks。
// recallLobby moves a Lobby task back onto Tasks when the frame mailbox already has one of its MailNeeds.
func (rt *runtime) recallLobby(fr *frame) {
	if fr == nil || len(fr.Lobby) == 0 || rt.State == nil {
		return
	}
	kept := make([]*task, 0, len(fr.Lobby))
	for _, t := range fr.Lobby {
		if t == nil {
			continue
		}
		matched := false
		for _, mail := range rt.State.Mails[fr.Id] {
			if slices.Contains(t.MailNeeds, mail.Type) {
				matched = true
				break
			}
		}
		if matched {
			t.Response = nil
			fr.Tasks = append(fr.Tasks, t)
			continue
		}
		kept = append(kept, t)
	}
	fr.Lobby = kept
}

func (rt *runtime) hasIdleTasks() bool {
	for _, fr := range rt.frames() {
		if fr != nil && len(fr.Lobby) > 0 {
			return true
		}
	}
	return false
}
