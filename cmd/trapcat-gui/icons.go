package main

import (
	"embed"

	tk "modernc.org/tk9.0"
)

// The icons are drawn in icons/source.html.
//
//go:embed icons/*.png
var iconFiles embed.FS

// icons are the pictures of the window, by file name without ".png".
type icons map[string]*tk.Img

func (i icons) get(name string) *tk.Img {
	if img, ok := i[name]; ok {
		return img
	}
	data, err := iconFiles.ReadFile("icons/" + name + ".png")
	if err != nil {
		panic(err) // a typing mistake in the code, found by the window test
	}
	i[name] = tk.NewPhoto(tk.Data(data))
	return i[name]
}

// tool is a button of the toolbar: a big icon with its name below.
type tool struct {
	button  *tk.ButtonWidget
	on, off *tk.Img
	enabled bool
}

func (a *app) newTool(parent *tk.FrameWidget, icon, text string, do func()) *tool {
	t := &tool{on: a.icons.get(icon), enabled: true}
	t.off = t.on
	t.button = parent.Button(tk.Txt(text), tk.Image(t.on), tk.Compound("top"), tk.Width(64), tk.Height(50),
		tk.Relief("flat"), tk.Overrelief("raised"), tk.Borderwidth(1), tk.Font(fontFamily(), 9), tk.Command(do))
	tk.Pack(t.button, tk.Side("left"), tk.Padx(1), tk.Pady(3))
	return t
}

// newSwitchedTool is a button that is only usable for some rows.
func (a *app) newSwitchedTool(parent *tk.FrameWidget, icon, text string, do func()) *tool {
	t := a.newTool(parent, icon, text, do)
	t.off = a.icons.get(icon + "-off")
	return t
}

func (t *tool) enable(on bool) {
	if t.enabled == on {
		return
	}
	t.enabled = on
	img := t.on
	if !on {
		img = t.off
	}
	t.button.Configure(tk.State(enabled(on)), tk.Image(img))
}
