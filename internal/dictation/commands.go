package dictation

import (
	"regexp"
	"strings"
	"unicode"
)

// Command is a spoken instruction recognized in a committed phrase.
type Command int

const (
	CmdNone       Command = iota
	CmdSend               // type what came before, then press Enter
	CmdDeleteLast         // erase the last phrase typed by typed
	CmdDeleteAll          // erase every phrase typed in this recording
	CmdStop               // end the recording
)

func (c Command) String() string {
	switch c {
	case CmdSend:
		return "send"
	case CmdDeleteLast:
		return "delete-last"
	case CmdDeleteAll:
		return "delete-all"
	case CmdStop:
		return "stop"
	default:
		return "none"
	}
}

// Whole-phrase commands, compared after removing spaces and punctuation.
// A command only fires when the speaker says it as its own phrase, so
// ordinary sentences such as "파일을 삭제했어" are typed as text.
var wholeCommands = map[string]Command{
	"오버": CmdSend, "over": CmdSend, "전송": CmdSend, "보내": CmdSend, "보내줘": CmdSend,

	"지워": CmdDeleteLast, "지워줘": CmdDeleteLast, "지워줄래": CmdDeleteLast,
	"삭제": CmdDeleteLast, "삭제해": CmdDeleteLast, "삭제해줘": CmdDeleteLast,
	"제거": CmdDeleteLast, "제거해": CmdDeleteLast, "제거해줘": CmdDeleteLast,
	"취소": CmdDeleteLast, "취소해": CmdDeleteLast, "취소해줘": CmdDeleteLast,
	"방금거지워": CmdDeleteLast, "방금거지워줘": CmdDeleteLast, "방금거삭제": CmdDeleteLast,

	"다지워": CmdDeleteAll, "다지워줘": CmdDeleteAll, "전부지워": CmdDeleteAll, "전부지워줘": CmdDeleteAll,
	"모두지워": CmdDeleteAll, "모두지워줘": CmdDeleteAll, "다삭제": CmdDeleteAll, "다삭제해줘": CmdDeleteAll,
	"전체삭제": CmdDeleteAll, "전부삭제": CmdDeleteAll,

	"그만": CmdStop, "녹음그만": CmdStop, "녹음종료": CmdStop, "받아쓰기종료": CmdStop, "받아쓰기그만": CmdStop,
}

// "...오버" at the end of a phrase sends the text before it, like a radio call.
var trailingSend = regexp.MustCompile(`(?i)[\s,.!?~…]+(오버|over)[\s.!?~…]*$`)

// ParseCommand inspects a committed phrase. It returns the command and, for
// a trailing "오버", the text to type before executing it.
func ParseCommand(phrase string) (Command, string) {
	if cmd, ok := wholeCommands[normalizeCommand(phrase)]; ok {
		return cmd, ""
	}
	if loc := trailingSend.FindStringIndex(phrase); loc != nil {
		if rest := strings.TrimSpace(phrase[:loc[0]]); rest != "" {
			return CmdSend, rest
		}
	}
	return CmdNone, phrase
}

func normalizeCommand(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || r == '~' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
