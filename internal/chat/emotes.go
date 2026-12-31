package chat

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"
)

// TwitchEmotes returns the emotes of Twitch in a message, name -> id. Twitch sends their
// places ("25:0-4,12-16/1902:6-10", counted in characters), the names are in the text.
func (m Message) TwitchEmotes() map[string]string {
	if m.Emotes == "" {
		return nil
	}
	text := m.Text
	if m.Kind == "event" { // the places belong to the words of the user after the notice
		_, text, _ = strings.Cut(text, " — ")
	}
	r, out := []rune(text), map[string]string{}
	for _, e := range strings.Split(m.Emotes, "/") {
		id, places, _ := strings.Cut(e, ":")
		first, _, _ := strings.Cut(places, ",")
		from, to, _ := strings.Cut(first, "-")
		a, err1 := strconv.Atoi(from)
		b, err2 := strconv.Atoi(to)
		if id == "" || err1 != nil || err2 != nil || a < 0 || b < a || b >= len(r) {
			continue
		}
		if name := string(r[a : b+1]); !strings.ContainsAny(name, " \t") {
			out[name] = id
		}
	}
	return out
}

// RoomID asks the chat for the number of a channel, which other services use as its address.
func RoomID(ctx context.Context, login string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := dialIRC(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "CAP REQ :twitch.tv/tags twitch.tv/commands\r\nPASS SCHMOOPIIE\r\nNICK justinfan%d\r\nJOIN #%s\r\n", 10000+rand.Intn(80000), login)
	r := bufio.NewReaderSize(conn, 16*1024)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", err
		}
		if tags, _, cmd, _ := parseIRC(line); cmd == "ROOMSTATE" {
			if id := tags["room-id"]; id != "" {
				return id, nil
			}
			return "", errors.New("the chat did not name the channel")
		}
	}
}
