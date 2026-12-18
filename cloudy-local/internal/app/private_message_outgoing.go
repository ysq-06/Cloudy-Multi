package app

import (
	"errors"
	"time"

	"netease-music-mygo/internal/music"
)

// Local presentation identity is separate from every server ID, including ID=0.
// Confirmed records retain their alias for pagination and never enter messages.
type privateOutgoing struct {
	key                  uint64
	message              music.PrivateMessage
	at                   time.Time
	entrance             privateBubbleEntrance
	divider              bool
	snapshot             *privateSendReveal
	confirmed            *privateMessageIdentity
	visual               *privateMessageIdentity // display association only, never confirmation
	failed, uncertain    bool
	detail               string
	failedAt, clearedAt  time.Time
	clearIcon, clearText float32
}

func (chat *privateChat) addOutgoing(text string, at time.Time, self string) *privateOutgoing {
	last := int64(0)
	if n := len(chat.messages); n > 0 {
		last = chat.messages[n-1].Time
	}
	for _, prior := range chat.outgoing {
		if prior.confirmed == nil {
			last = prior.message.Time
		}
	}
	chat.nextOutgoing++
	out := &privateOutgoing{
		key: chat.nextOutgoing, at: at, snapshot: newPrivateSendReveal(chat, text),
		message: music.PrivateMessage{Time: at.UnixMilli(), From: music.User{ID: self}, Text: text, EchoText: text},
		divider: last == 0 || at.UnixMilli()-last > 5*60*1000,
	}
	chat.outgoing = append(chat.outgoing, out)
	chat.historyRows = nil
	return out
}

func (out *privateOutgoing) fail(err error) {
	if out == nil || out.confirmed != nil || out.failed {
		return
	}
	out.failed, out.uncertain = true, privateSendUncertain(err)
	if !out.uncertain {
		out.detail = privateSendFailure(err)
		return
	}
	out.detail = "发送结果待确认，请先查看消息记录，勿重复发送。"
	if reason := music.Reason(err); reason != "" {
		out.detail = reason + "。请先刷新消息确认，再决定是否重试。"
	} else if err != nil {
		out.detail += " " + err.Error()
	}
}

// privateSendFailure says why a send that surely failed did, in words the
// listener reads: the source's reason when it gave one.
func privateSendFailure(err error) string {
	if reason := music.Reason(err); reason != "" {
		return reason + "，消息没有发出。"
	}
	switch {
	case errors.Is(err, music.ErrRateLimited):
		return "发送太频繁，消息没有发出，请稍后再试。"
	case errors.Is(err, music.ErrSignIn):
		return "登录已失效，消息没有发出，请重新登录。"
	case errors.Is(err, music.ErrSendRejected):
		return accountSourceName() + "拒绝了这条消息，没有发出。"
	}
	return "消息没有发出。"
}

// All outstanding snapshots take part, even an RPC still in flight: two same-
// text sends must never greedily claim a single server row. History, not ACK,
// is the authority; a late unique match can also clear an uncertain failure.
func (chat *privateChat) reconcileOutgoing(self string) bool {
	changed := false
	claimed := map[privateMessageIdentity]bool{}
	for _, out := range chat.outgoing {
		if out.confirmed != nil {
			claimed[*out.confirmed] = true
		}
	}
	for {
		counts := map[privateMessageIdentity]int{}
		candidates := map[*privateOutgoing]*privateMessageIdentity{}
		for _, out := range chat.outgoing {
			if out.confirmed == nil {
				if id := out.snapshot.confirmed(chat.messages, self, claimed); id != nil {
					candidates[out] = id
					counts[*id]++
				}
			}
		}
		progress := false
		for out, id := range candidates {
			if counts[*id] == 1 {
				out.confirmed, out.failed = id, false
				out.snapshot = nil
				claimed[*id] = true
				changed, progress = true, true
			}
		}
		if !progress {
			break
		}
	}
	return changed
}
