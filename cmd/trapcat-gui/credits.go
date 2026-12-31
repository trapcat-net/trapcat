package main

import (
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/version"
)

const (
	creditsWidth  = 380
	creditsHeight = 270
	creditsLine   = 25
	creditsSpeed  = 40 * time.Millisecond // per pixel
	creditsPause  = 50                    // steps before the cover starts to move
	coverWidth    = 386                   // of icons/cover.png, as wide as the box with its border
	coverHeight   = 196
)

type creditLine struct {
	text    string
	heading bool
}

func creditLines() []creditLine {
	return []creditLine{
		{"Build " + version.Build + " · " + version.Codename, false}, {},
		{"Created by:", true}, {"Andi", false}, {},
		{"VPN lists:", true}, {"X4BNet", false}, {"IPLocate.io", false}, {},
		{"Tor list:", true}, {"The Tor Project", false}, {},
		{"Providers and countries:", true}, {"iptoasn.com", false}, {},
		{"Thank you", true}, {"for using Trapcat", false},
	}
}

// credits is the black box behind the logo, where the cover and the names
// move up.
type credits struct {
	box   *tk.CanvasWidget
	cover *tk.Img
	done  chan struct{}
	pause int // steps left before it moves
	at    int // where the top of the cover is
}

// toggleCredits opens the box, or closes it if it is open.
func (v *view) toggleCredits() {
	if v.credits != nil {
		v.credits.close()
		v.credits = nil
		return
	}
	c := &credits{
		box:   v.app.page.Canvas(tk.Width(creditsWidth), tk.Height(creditsHeight), tk.Background("black"), tk.Relief("raised"), tk.Borderwidth(3), tk.Highlightthickness(0)),
		cover: v.app.icons.get("cover"),
		done:  make(chan struct{}),
		pause: creditsPause,
	}
	v.credits = c
	tk.Place(c.box, tk.Relx(0.5), tk.Rely(0.5), tk.Anchor("center"))
	tk.Bind(c.box, "<Button-1>", tk.Command(v.toggleCredits))
	c.draw()
	go func() {
		t := time.NewTicker(creditsSpeed)
		defer t.Stop()
		for {
			select {
			case <-c.done:
				return
			case <-t.C:
				tk.PostEvent(func() {
					if v.credits == c {
						c.step()
					}
				}, true)
			}
		}
	}()
}

func (c *credits) close() {
	close(c.done)
	tk.Destroy(c.box)
}

// step moves everything up, as at the end of a film. After the last name it
// starts again from below.
func (c *credits) step() {
	if c.pause > 0 {
		c.pause--
		return
	}
	if c.at--; c.at < -coverHeight-(len(creditLines())+1)*creditsLine {
		c.at = creditsHeight
	}
	c.draw()
}

func (c *credits) draw() {
	c.box.Delete("all")
	if c.at > -coverHeight {
		c.box.CreateImage(0, c.at, tk.Image(c.cover), tk.Anchor("nw"))
	}
	for i, l := range creditLines() {
		y := c.at + coverHeight + (i+1)*creditsLine
		if l.text == "" || y < -creditsLine || y > creditsHeight+creditsLine {
			continue
		}
		color, weight := "white", "normal"
		if l.heading {
			color, weight = "#46d26e", "bold"
		}
		c.box.CreateText(coverWidth/2, y, tk.Txt(l.text), tk.Fill(color), tk.Font("Arial", 13, weight))
	}
}
