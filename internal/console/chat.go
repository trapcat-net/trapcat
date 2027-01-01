package console

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// The panel as text, for games whose scripts cannot show dialogs: each
// screen is a few lines in the chat, and the admin answers with "/tc 2".

const (
	chatBack  = "back"
	chatYes   = "ok"
	chatEmpty = "-"
)

// panelInChat opens the panel, or goes on after an answer.
func (c *Console) panelInChat(ctx context.Context, sessionID string, id, serial int, vouched bool, args string) (string, bool) {
	answer := PanelAnswer{}
	if args != "" {
		now, ok := c.current(sessionID, id, serial)
		if !ok {
			return "The panel is not open. Type /tc first.", false
		}
		var wrong string
		if answer, wrong = understand(now, args); wrong != "" {
			return wrong, false
		}
	}
	d, message := c.Panel(ctx, sessionID, id, serial, vouched, answer)
	if d.Number == 0 {
		return message, false
	}
	return chatText(d), true
}

// current returns the dialog that a player sees now.
func (c *Console) current(sessionID string, id, serial int) (Dialog, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	session := c.sessions[sessionID]
	if session == nil {
		return Dialog{}, false
	}
	now, ok := session.panels[id]
	return now.screen.Dialog, ok && now.serial == serial
}

// understand turns what an admin typed into a click. If it makes no sense,
// the text says what to type.
func understand(d Dialog, args string) (PanelAnswer, string) {
	a := PanelAnswer{Number: d.Number, Row: -1}
	goBack := strings.EqualFold(args, chatBack)
	switch d.Kind {
	case dialogList:
		rows := strings.Count(d.Text, "\n") + 1
		n, err := strconv.Atoi(args)
		if goBack && d.Right == "Back" {
			return a, ""
		}
		if err != nil || n < 1 || n > rows {
			return a, fmt.Sprintf("Type /tc and a number from 1 to %d.", rows)
		}
		a.Left, a.Row = true, n-1
	case dialogInput:
		if goBack {
			return a, ""
		}
		if a.Left = true; args != chatEmpty {
			a.Input = args
		}
	default:
		a.Left = d.Left == "Back" // it can be either button
		if !goBack {
			if a.Left || !strings.EqualFold(args, chatYes) {
				return a, hint(d)
			}
			a.Left = true
		}
	}
	return a, ""
}

func chatText(d Dialog) string {
	text := d.Text
	if d.Kind == dialogList {
		rows := strings.Split(text, "\n")
		for i := range rows {
			rows[i] = fmt.Sprintf("%d. %s", i+1, rows[i])
		}
		text = strings.Join(rows, "\n")
	}
	return "--- " + d.Title + " ---\n" + text + "\n" + hint(d)
}

// hint says how to go on.
func hint(d Dialog) string {
	switch {
	case d.Kind == dialogList && d.Right == "Back":
		return "Type /tc NUMBER, or /tc " + chatBack
	case d.Kind == dialogList:
		return "Type /tc NUMBER"
	case d.Kind == dialogInput:
		return "Type /tc TEXT, /tc " + chatEmpty + " for no text, or /tc " + chatBack
	case d.Left == "Back":
		return "Type /tc " + chatBack
	default:
		return "Type /tc " + chatYes + " to " + strings.ToLower(d.Left) + ", or /tc " + chatBack
	}
}
