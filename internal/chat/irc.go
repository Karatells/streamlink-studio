package chat

import (
	"strconv"
	"strings"
	"time"
)

func ircUnescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 's':
			b.WriteByte(' ')
		case ':':
			b.WriteByte(';')
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func cleanChatText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, s)
}

// parseIRC splits one IRC line into tags, command and parameters.
func parseIRC(line string) (tags map[string]string, prefix, cmd string, params []string) {
	line = strings.TrimRight(line, "\r\n")
	if strings.HasPrefix(line, "@") {
		t, rest, _ := strings.Cut(line[1:], " ")
		tags = map[string]string{}
		for _, kv := range strings.Split(t, ";") {
			k, v, _ := strings.Cut(kv, "=")
			tags[k] = ircUnescape(v)
		}
		line = strings.TrimLeft(rest, " ")
	}
	if strings.HasPrefix(line, ":") {
		p, rest, _ := strings.Cut(line[1:], " ")
		prefix = p
		line = strings.TrimLeft(rest, " ")
	}
	for line != "" {
		if strings.HasPrefix(line, ":") {
			params = append(params, line[1:])
			break
		}
		p, rest, _ := strings.Cut(line, " ")
		if cmd == "" {
			cmd = p
		} else {
			params = append(params, p)
		}
		line = strings.TrimLeft(rest, " ")
	}
	return
}

// toMsg converts a PRIVMSG / USERNOTICE into a ChatMsg (ok=false: not a chat line).
func toMsg(tags map[string]string, prefix, cmd string, params []string, start time.Time) (Message, bool) {
	at := time.Now()
	if ms, err := strconv.ParseInt(tags["tmi-sent-ts"], 10, 64); err == nil && ms > 0 {
		at = time.UnixMilli(ms)
	}
	msg := Message{T: at, ID: tags["id"], Color: tags["color"], Emotes: tags["emotes"]}
	if off := at.Sub(start).Seconds(); off > 0 {
		msg.Offset = off
	}
	if b := tags["badges"]; b != "" {
		for _, x := range strings.Split(b, ",") {
			name, _, _ := strings.Cut(x, "/")
			msg.Badges = append(msg.Badges, name)
		}
	}
	nick, _, _ := strings.Cut(prefix, "!")
	msg.User = nick
	msg.Name = tags["display-name"]
	if msg.Name == "" {
		msg.Name = nick
	}
	if id := tags["reply-parent-msg-id"]; id != "" {
		msg.Reply = &Reply{ID: id, User: tags["reply-parent-user-login"], Name: tags["reply-parent-display-name"], Text: cleanChatText(tags["reply-parent-msg-body"])}
	}
	text := ""
	if len(params) >= 2 {
		text = params[1]
	}
	switch cmd {
	case "PRIVMSG":
		msg.Kind = "msg"
		if strings.HasPrefix(text, "\x01ACTION ") && strings.HasSuffix(text, "\x01") {
			msg.Kind, text = "action", strings.TrimSuffix(strings.TrimPrefix(text, "\x01ACTION "), "\x01")
		}
		msg.Text = cleanChatText(text)
		return msg, msg.Text != ""
	case "USERNOTICE": // subs, gifts, raids, ...
		msg.Kind = "event"
		sys := cleanChatText(tags["system-msg"])
		if sys == "" {
			return msg, false
		}
		msg.Text = sys
		if text != "" {
			msg.Text += " — " + cleanChatText(text)
		}
		return msg, true
	}
	return msg, false
}
