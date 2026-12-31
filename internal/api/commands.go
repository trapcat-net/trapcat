package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"

	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// What fits into a game's chat, and into the memory of a script.
const (
	maxCommand  = 512 // bytes
	chatLine    = 128 // characters
	chatMessage = 1300
	dialogLine  = 90
	maxPlayerID = 100_000
)

// players lists who is on the game servers.
func (s *Server) players(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, s.Console.Players())
}

// command carries out a command from the admin window or a terminal.
func (s *Server) command(w http.ResponseWriter, r *http.Request) {
	var req wire.CommandRequest
	if !s.read(w, r, &req) {
		return
	}
	if len(req.Command) > maxCommand {
		s.writeError(w, http.StatusBadRequest, fmt.Sprintf("command: must be at most %d bytes", maxCommand))
		return
	}
	text, ok := s.Console.Run(r.Context(), req.Command)
	s.writeJSON(w, http.StatusOK, wire.CommandResult{OK: ok, Text: text})
}

// simpleCommand carries out a command that a player typed in the game, and
// answers with lines for the chat.
func (s *Server) simpleCommand(w http.ResponseWriter, r *http.Request, form url.Values) {
	id, err1 := strconv.Atoi(form.Get("player"))
	serial, err2 := strconv.Atoi(form.Get("serial"))
	if err1 != nil || err2 != nil {
		s.writeText(w, http.StatusBadRequest, "error: player and serial: must be whole numbers")
		return
	}
	line := form.Get("command")
	if len(line) > maxCommand {
		s.writeText(w, http.StatusBadRequest, fmt.Sprintf("error: command: must be at most %d bytes", maxCommand))
		return
	}
	text, _ := s.Console.RunInGame(r.Context(), form.Get("session"), id, serial, form.Get("admin") == "1", line)
	s.writeText(w, http.StatusOK, chatText(form, text))
}

// simplePanel opens the panel of an admin in the game, or goes on after an
// answer to one of its dialogs. The answer has the number and kind of the
// next dialog in the first line, then the title, the two buttons, and the
// text. Number 0 is no dialog, and then the second line is for the chat.
func (s *Server) simplePanel(w http.ResponseWriter, r *http.Request, form url.Values) {
	n := map[string]int{}
	for _, field := range []string{"player", "serial", "dialog", "button", "row"} {
		var err error
		if n[field], err = strconv.Atoi(form.Get(field)); err != nil {
			s.writeText(w, http.StatusBadRequest, "error: "+field+": must be a whole number")
			return
		}
	}
	if len(form.Get("input")) > maxCommand {
		s.writeText(w, http.StatusBadRequest, fmt.Sprintf("error: input: must be at most %d bytes", maxCommand))
		return
	}
	d, message := s.Console.Panel(r.Context(), form.Get("session"), n["player"], n["serial"], form.Get("admin") == "1",
		console.PanelAnswer{Number: n["dialog"], Left: n["button"] == 1, Row: n["row"], Input: form.Get("input")})
	if d.Number == 0 {
		s.writeText(w, http.StatusOK, "0 0\n"+firstLine(forGame(message)))
		return
	}
	s.writeText(w, http.StatusOK, fmt.Sprintf("%d %d\n%s\n%s\n%s\n%s",
		d.Number, d.Kind, firstLine(forGame(d.Title)), d.Left, d.Right, wrapForGame(d.Text, dialogLine)))
}

// simpleSync takes the news about the players of a game server. Each line of
// players is a number, a serial, an IP, an account and a name, separated by
// tabs, or only the number of a player who left. The answer is the session,
// and a line with number, serial and message for each player to kick.
func (s *Server) simpleSync(w http.ResponseWriter, r *http.Request, form url.Values) {
	svc, err := s.service(form.Get("service"))
	if err != nil {
		s.writeText(w, http.StatusBadRequest, "error: "+err.Error())
		return
	}
	var (
		joined []console.Player
		left   []int
	)
	for line := range strings.Lines(form.Get("players")) {
		f := strings.SplitN(strings.TrimRight(line, "\r\n"), "\t", 5) // a name may hold a tab
		id, err := strconv.Atoi(f[0])
		if err != nil || id < 0 || id > maxPlayerID || (len(f) != 1 && len(f) != 5) {
			s.writeText(w, http.StatusBadRequest, "error: players: each line must be a number, serial, IP, account and name, or only a number")
			return
		}
		if len(f) == 1 {
			left = append(left, id)
			continue
		}
		serial, err1 := strconv.Atoi(f[1])
		ip, err2 := parseIP(f[2])
		if err1 != nil || err2 != nil || serial < 1 {
			left = append(left, id) // one strange player must not hide the others
			continue
		}
		p := console.Player{ID: id, Serial: serial, IP: ip}
		// Values that cannot be used are left out, as for a connection.
		p.ClientID, _ = identity.ParseClientID(f[3])
		p.Name, _ = identity.ParseName(f[4])
		joined = append(joined, p)
	}
	session, kicks := s.Console.Sync(svc.Name, form.Get("session"), joined, left)
	out := session
	for _, k := range kicks {
		out += fmt.Sprintf("\n%d %d %s", k.ID, k.Serial, firstLine(chatText(form, k.Message)))
	}
	s.writeText(w, http.StatusOK, out)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// forGame wraps text for a chat, in the code page that older games use.
func forGame(text string) string { return wrapForGame(text, chatLine) }

// chatText does the same, and leaves the letters as they are for a game that
// asks for utf8=1.
func chatText(form url.Values, text string) string {
	if form.Get("utf8") != "1" {
		return forGame(text)
	}
	if text = wrap(text, chatLine); len(text) > chatMessage {
		text = strings.ToValidUTF8(text[:chatMessage-4], "") + "\n..."
	}
	return text
}

func wrapForGame(text string, width int) string {
	// Braces change the color in some games.
	text = strings.NewReplacer("{", "(", "}", ")").Replace(wrap(text, width))
	out, err := encoding.ReplaceUnsupported(charmap.Windows1252.NewEncoder()).String(text)
	if err != nil {
		return "The answer cannot be shown in the game."
	}
	out = strings.ReplaceAll(out, "\x1a", "?")
	if len(out) > chatMessage {
		out = out[:chatMessage-4] + "\n..."
	}
	return out
}

func wrap(text string, width int) string {
	lines := []string{}
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\n")
		for len([]rune(line)) > width {
			r := []rune(line)
			at := strings.LastIndex(string(r[:width]), " ")
			if at <= 0 {
				at = len(string(r[:width]))
			}
			lines = append(lines, line[:at])
			line = strings.TrimSpace(line[at:])
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
