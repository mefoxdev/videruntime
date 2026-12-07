package runtime

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/mefoxdev/vide-formats/assets"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

// The part of the script host that is about UI nodes (docs/ui.md, section 11):
// the vm.UIHost methods and the properties of UI entities.

// IsUI implements vm.UIHost.
func (h *scriptHost) IsUI(id vm.ObjID) bool {
	e := h.w.byID[int(id)]
	return e != nil && e.ui != nil
}

// UIEvent implements vm.UIHost.
func (h *scriptHost) UIEvent(id vm.ObjID, name string) bool {
	if h.w.ui == nil || h.w.life != nil {
		return false
	}
	e := h.w.byID[int(id)]
	if e == nil || e.ui == nil {
		return false
	}
	bit := uiEventBit(name)
	return bit != 0 && h.w.ui.cur[e.ui]&bit != 0
}

// Toast implements vm.UIHost: "show toast ...". A world without UI nodes gets
// its (empty) UI on the first toast.
func (h *scriptHost) Toast(text string) error {
	if h.w.life != nil {
		return errOfflineNoSpawn
	}
	if h.w.ui == nil {
		h.w.ui = NewUI(h.w.scene, h.w.src, h.w.logMsg)
	}
	h.w.ui.Toast(text)
	return nil
}

func uiErr(code, msg, hint string) error { return &vm.HostError{Code: code, Message: msg, Hint: hint} }

func notFor(prop, kinds string) error {
	return uiErr(vm.CodeUINode, "Свойство «"+prop+"» есть только у узлов: "+kinds+".", "")
}

// itemText turns a value of a script list into an item: a text is a title, a
// list of up to three texts is [title, subtitle, icon].
func itemOf(v vm.Value) uilayout.Item {
	clip := func(s string) string {
		if utf8.RuneCountInString(s) > uispec.MaxItemText {
			return string([]rune(s)[:uispec.MaxItemText])
		}
		return s
	}
	str := func(v vm.Value) string {
		switch v.K {
		case vm.KText:
			return clip(v.S)
		case vm.KNum:
			return vm.FormatNum(v.N)
		}
		return ""
	}
	if v.K == vm.KList && v.L != nil {
		var it uilayout.Item
		for i, x := range v.L.Items {
			switch i {
			case 0:
				it.Title = str(x)
			case 1:
				it.Sub = str(x)
			case 2:
				it.Icon = str(x)
			}
		}
		return it
	}
	return uilayout.Item{Title: str(v)}
}

// getUIProp reads a property of a UI entity. handled is false for properties
// the generic code answers (name, tag, ...).
func (h *scriptHost) getUIProp(e *Entity, p vm.Prop) (v vm.Value, handled bool, err error) {
	u, n := h.w.ui, e.ui
	switch p {
	case vm.PropX, vm.PropY, vm.PropWidth, vm.PropHeight:
		u.Tree.Layout()
		px, py := 0.0, 0.0
		if n.Parent != nil {
			px, py = n.Parent.X, n.Parent.Y
		}
		switch p {
		case vm.PropX:
			return vm.Num(n.X - px), true, nil
		case vm.PropY:
			return vm.Num(n.Y - py), true, nil
		case vm.PropWidth:
			return vm.Num(n.W), true, nil
		}
		return vm.Num(n.H), true, nil
	case vm.PropVisible:
		return vm.Bool(!n.P.Hidden), true, nil
	case vm.PropText:
		return vm.Text(n.P.Text), true, nil
	case vm.PropTint:
		if n.P.Color != nil {
			return vm.Text(colorText(*n.P.Color)), true, nil
		}
		return vm.Text(""), true, nil
	case vm.PropImage:
		if n.Kind == uispec.Button {
			return vm.Text(n.P.Icon), true, nil
		}
		return vm.Text(n.P.Texture), true, nil
	case vm.PropFontSize:
		return vm.Num(u.FontSize(n)), true, nil // the size in force, also while font_size is 0 (the theme decides)
	case vm.PropValue:
		return vm.Num(n.P.Value), true, nil
	case vm.PropChecked:
		return vm.Bool(n.P.Checked), true, nil
	case vm.PropDisabled:
		return vm.Bool(n.P.Disabled), true, nil
	case vm.PropSelected:
		if n.Kind == uispec.OptionButton || n.Kind == uispec.TabContainer {
			return vm.Num(float64(n.P.Selected)), true, nil
		}
		return vm.Num(float64(n.Selected + 1)), true, nil
	case vm.PropCurrent:
		return vm.Num(float64(n.P.Selected)), true, nil
	case vm.PropPrefix:
		return vm.Text(n.P.Prefix), true, nil
	case vm.PropSuffix:
		return vm.Text(n.P.Suffix), true, nil
	case vm.PropGroup:
		return vm.Text(n.P.Group), true, nil
	case vm.PropSplit:
		return vm.Num(n.P.Split), true, nil
	case vm.PropFocused:
		return vm.Bool(u.Tree.Focus() == n), true, nil
	case vm.PropHovered:
		return vm.Bool(n.Hover), true, nil
	case vm.PropScroll:
		return vm.Num(n.ScrollY), true, nil
	case vm.PropScrollTo:
		return vm.Num(0), true, nil
	case vm.PropPlaceholder:
		return vm.Text(n.P.Placeholder), true, nil
	case vm.PropTooltip:
		return vm.Text(n.P.Tooltip), true, nil
	case vm.PropVariant:
		return vm.Text(n.P.Variant), true, nil
	case vm.PropTheme:
		return vm.Text(n.P.Theme), true, nil
	case vm.PropItems:
		// A copy: changing it does not change the list ("add x to list.items" does
		// nothing; assign the whole list back). Rows with a subtitle or an icon come back
		// as [title, subtitle, icon], plain ones as their title.
		items := make([]vm.Value, len(n.Items))
		for i, it := range n.Items {
			if n.Kind == uispec.Menu {
				items[i] = vm.Text(it.MenuText())
			} else if it.Sub == "" && it.Icon == "" {
				items[i] = vm.Text(it.Title)
			} else {
				items[i] = vm.NewList(vm.Text(it.Title), vm.Text(it.Sub), vm.Text(it.Icon))
			}
		}
		return vm.NewList(items...), true, nil
	case vm.PropAngle, vm.PropFlip, vm.PropLayer, vm.PropZ, vm.PropAnimation, vm.PropLight, vm.PropLightColor:
		return vm.Value{}, true, uiErr(vm.CodeUIValue, "У узлов интерфейса нет свойств «angle», «flip», «layer», «z», «animation», «light» и «light_color».", "Интерфейс рисуется поверх мира в порядке дерева узлов.")
	}
	return vm.Value{}, false, nil
}

func isKind(n *uilayout.Node, kinds ...uispec.Kind) bool {
	for _, k := range kinds {
		if n.Kind == k {
			return true
		}
	}
	return false
}

// setUIProp writes a property of a UI entity.
func (h *scriptHost) setUIProp(e *Entity, p vm.Prop, v vm.Value) (handled bool, err error) {
	u, n := h.w.ui, e.ui
	t := u.Tree
	switch p {
	case vm.PropX, vm.PropY:
		if n.Parent != nil && n.Parent.Kind != uispec.Canvas && n.Parent.Kind != uispec.Panel {
			return true, uiErr(vm.CodeUIValue, "Положение узла внутри контейнера задаёт сам контейнер: «x» и «y» здесь менять нельзя.",
				"Поменяйте положение узла внутри Canvas или Panel (по якорям), либо порядок узлов в контейнере.")
		}
		t.Layout()
		px, py := 0.0, 0.0
		if n.Parent != nil {
			px, py = n.Parent.X, n.Parent.Y
		}
		lim := func(f float64) float64 { return math.Min(math.Max(f, -uispec.MaxCoord), uispec.MaxCoord) }
		if p == vm.PropX {
			d := v.N - (n.X - px)
			n.P.Offsets[0], n.P.Offsets[2] = lim(n.P.Offsets[0]+d), lim(n.P.Offsets[2]+d)
		} else {
			d := v.N - (n.Y - py)
			n.P.Offsets[1], n.P.Offsets[3] = lim(n.P.Offsets[1]+d), lim(n.P.Offsets[3]+d)
		}
		n.Touch()
		return true, nil
	case vm.PropWidth, vm.PropHeight:
		w := math.Min(math.Max(v.N, 0), uispec.MaxCoord)
		lim := func(f float64) float64 { return math.Min(math.Max(f, -uispec.MaxCoord), uispec.MaxCoord) }
		if p == vm.PropWidth {
			n.P.MinW = w
			if n.P.Anchors[0] == n.P.Anchors[2] {
				n.P.Offsets[2] = lim(n.P.Offsets[0] + w)
			}
		} else {
			n.P.MinH = w
			if n.P.Anchors[1] == n.P.Anchors[3] {
				n.P.Offsets[3] = lim(n.P.Offsets[1] + w)
			}
		}
		n.Touch()
		return true, nil
	case vm.PropVisible:
		t.SetHidden(n, !v.IsTrue())
		e.Visible = v.IsTrue()
		return true, nil
	case vm.PropText:
		if utf8.RuneCountInString(v.S) > uispec.MaxText {
			return true, uiErr(vm.CodeUIValue, fmt.Sprintf("Текст узла интерфейса — не больше %d символов.", uispec.MaxText), "")
		}
		switch n.Kind {
		case uispec.TextInput, uispec.TextArea:
			t.SetText(n, v.S)
		case uispec.Label, uispec.Button, uispec.CheckBox, uispec.RadioButton, uispec.Dialog:
			n.P.Text = v.S
			n.Touch()
		default:
			return true, notFor("text", "Label, Button, CheckBox, RadioButton, TextInput, TextArea, Dialog")
		}
		return true, nil
	case vm.PropTint:
		if v.S == "" {
			n.P.Color = nil
			return true, nil
		}
		c, ok := parseColor(v.S)
		if !ok {
			return true, uiErr(vm.CodeWrongType, "Не знаю цвет «"+v.S+"».", "Цвет — имя (red, white, ...) или код вроде \"#ff8800\".")
		}
		n.P.Color = &c
		return true, nil
	case vm.PropImage:
		rel := ""
		if v.S != "" {
			rel = v.S
			if !strings.Contains(rel, "/") {
				rel = "assets/" + rel
			}
			if !assets.ValidPath(rel) {
				return true, uiErr("TD304", "Плохое имя картинки «"+v.S+"».", "")
			}
			if _, err := u.Image(rel); err != nil {
				return true, uiErr("TD304", "Не нашёл или не смог открыть картинку «"+v.S+"» в проекте.", "Пишите имя файла из папки assets, например \"icon.png\".")
			}
		}
		switch n.Kind {
		case uispec.Image:
			n.P.Texture = rel
		case uispec.Button:
			n.P.Icon = rel
		default:
			return true, notFor("image", "Image, Button")
		}
		n.Touch()
		return true, nil
	case vm.PropFontSize:
		if v.N != 0 && (v.N < uispec.MinFontSize || v.N > uispec.MaxFontSize) { // 0: back to the size of the theme
			return true, uiErr(vm.CodeUIValue, fmt.Sprintf("Размер шрифта — от %g до %g (0 — как в теме).", uispec.MinFontSize, uispec.MaxFontSize), "")
		}
		n.P.FontSize = v.N
		n.TouchStyle()
		return true, nil
	case vm.PropValue:
		switch {
		case n.Kind == uispec.SpinBox:
			t.SetSpin(n, v.N)
		case isKind(n, uispec.Slider, uispec.ProgressBar):
			n.P.Value = n.P.Clamp(v.N)
		default:
			return true, notFor("value", "Slider, ProgressBar, SpinBox")
		}
		return true, nil
	case vm.PropChecked:
		if !isKind(n, uispec.CheckBox, uispec.Button, uispec.RadioButton) {
			return true, notFor("checked", "CheckBox, Button, RadioButton")
		}
		t.SetChecked(n, v.IsTrue())
		return true, nil
	case vm.PropCurrent:
		if n.Kind != uispec.TabContainer {
			return true, notFor("current", "TabContainer")
		}
		i := int(math.Round(math.Min(math.Max(v.N, 1), 1e9)))
		if i > len(n.Kids) {
			return true, uiErr(vm.CodeUIValue, fmt.Sprintf("Во вкладках %d страниц, а открыть пытаетесь %d-ю.", len(n.Kids), i), "Нумерация с единицы.")
		}
		t.SetTab(n, i-1)
		return true, nil
	case vm.PropPrefix, vm.PropSuffix:
		if n.Kind != uispec.SpinBox {
			return true, notFor("prefix и suffix", "SpinBox")
		}
		if utf8.RuneCountInString(v.S) > 32 {
			return true, uiErr(vm.CodeUIValue, "Приставка и суффикс — не больше 32 символов.", "")
		}
		if p == vm.PropPrefix {
			n.P.Prefix = v.S
		} else {
			n.P.Suffix = v.S
		}
		n.Touch()
		return true, nil
	case vm.PropGroup:
		if !isKind(n, uispec.Button, uispec.RadioButton) {
			return true, notFor("group", "Button, RadioButton")
		}
		if utf8.RuneCountInString(v.S) > uispec.MaxNameRef {
			return true, uiErr(vm.CodeUIValue, "Название группы слишком длинное.", "")
		}
		n.P.Group = v.S
		return true, nil
	case vm.PropSplit:
		if !isKind(n, uispec.HSplit, uispec.VSplit) {
			return true, notFor("split", "HSplit, VSplit")
		}
		n.P.Split = math.Min(math.Max(v.N, 0), 1)
		n.Touch()
		return true, nil
	case vm.PropDisabled:
		n.P.Disabled = v.IsTrue()
		return true, nil
	case vm.PropSelected:
		if n.Kind == uispec.OptionButton || n.Kind == uispec.TabContainer {
			i := int(math.Round(math.Min(math.Max(v.N, 0), 1e9)))
			limit := len(n.Items)
			if n.Kind == uispec.TabContainer {
				limit = len(n.Kids)
				if i == 0 {
					i = 1
				}
			}
			if i > limit {
				return true, uiErr(vm.CodeUIValue, fmt.Sprintf("Элементов %d, а выбрать пытаетесь %d-й.", limit, i), "Нумерация с единицы; 0 — ничего (у вкладок — первая).")
			}
			if n.Kind == uispec.TabContainer {
				t.SetTab(n, i-1)
			} else {
				n.P.Selected = i
			}
			return true, nil
		}
		if n.Kind != uispec.ItemList {
			return true, notFor("selected", "ItemList, OptionButton, TabContainer")
		}
		i := int(math.Round(math.Min(math.Max(v.N, 0), 1e9))) - 1
		if i >= len(n.Items) {
			return true, uiErr(vm.CodeUIValue, fmt.Sprintf("В списке %d элементов, а выбрать пытаетесь %d-й.", len(n.Items), i+1), "Нумерация с единицы; 0 — снять выбор.")
		}
		t.Select(n, i)
		return true, nil
	case vm.PropFocused:
		if v.IsTrue() {
			t.Layout()
			if !t.SetFocus(n) {
				return true, uiErr(vm.CodeUIValue, "Этот узел сейчас не может получить фокус (скрыт, выключен или фокус у него отключён).", "")
			}
		} else if t.Focus() == n {
			t.SetFocus(nil)
		}
		return true, nil
	case vm.PropScroll:
		if !isKind(n, uispec.Scroll, uispec.ItemList, uispec.TextArea) {
			return true, notFor("scroll", "Scroll, ItemList, TextArea")
		}
		t.Layout()
		t.SetScroll(n, n.ScrollX, v.N)
		return true, nil
	case vm.PropScrollTo:
		if n.Kind != uispec.ItemList {
			return true, notFor("scroll_to", "ItemList")
		}
		t.ScrollToItem(n, int(math.Round(math.Min(math.Max(v.N, 1), 1e9)))-1)
		return true, nil
	case vm.PropPlaceholder:
		if n.Kind != uispec.TextInput {
			return true, notFor("placeholder", "TextInput")
		}
		if utf8.RuneCountInString(v.S) > 200 {
			return true, uiErr(vm.CodeUIValue, "Подсказка поля — не больше 200 символов.", "")
		}
		n.P.Placeholder = v.S
		return true, nil
	case vm.PropTooltip:
		if utf8.RuneCountInString(v.S) > uispec.MaxTooltip {
			return true, uiErr(vm.CodeUIValue, fmt.Sprintf("Всплывающая подсказка — не больше %d символов.", uispec.MaxTooltip), "")
		}
		n.P.Tooltip = v.S
		return true, nil
	case vm.PropVariant:
		if strings.ContainsAny(v.S, ". ") {
			return true, uiErr(vm.CodeUIValue, "Название варианта — одно слово без точек и пробелов.", "")
		}
		n.P.Variant = v.S
		n.TouchStyle()
		return true, nil
	case vm.PropTheme:
		rel := v.S
		if rel != "" {
			if !strings.Contains(rel, "/") {
				rel = uispec.ThemesDir + "/" + strings.TrimSuffix(rel, ".vide.json") + ".vide.json"
			}
			if !validThemeRef(rel) || u.Theme(rel) == nil {
				return true, uiErr("TD304", "Не нашёл тему «"+v.S+"» в "+uispec.ThemesDir+".", "Тема — файл game/themes/имя.vide.json.")
			}
		}
		n.P.Theme = rel
		n.TouchStyle()
		n.Walk(func(c *uilayout.Node) { c.TouchStyle() })
		return true, nil
	case vm.PropItems:
		if !isKind(n, uispec.ItemList, uispec.OptionButton, uispec.TabContainer, uispec.Menu) {
			return true, notFor("items", "ItemList, OptionButton, TabContainer, Menu")
		}
		if v.K != vm.KList || v.L == nil {
			return true, uiErr(vm.CodeWrongType, "В «items» записывается список.", "")
		}
		items := make([]uilayout.Item, len(v.L.Items))
		for i, x := range v.L.Items {
			items[i] = itemOf(x)
			if n.Kind == uispec.Menu {
				items[i] = uilayout.ParseMenuItem(itemOf(x).Title)
			}
		}
		if n.Kind == uispec.OptionButton || n.Kind == uispec.TabContainer {
			if n.Kind == uispec.OptionButton && n.P.Selected > len(items) {
				n.P.Selected = 0
			}
			n.Items = items
			n.Touch()
			return true, nil
		}
		n.SetItems(items)
		h.w.scripts.eng.Charge(len(items) / 16)
		return true, nil
	case vm.PropAngle, vm.PropFlip, vm.PropLayer, vm.PropZ, vm.PropAnimation, vm.PropLight, vm.PropLightColor:
		return true, uiErr(vm.CodeUIValue, "У узлов интерфейса нет свойств «angle», «flip», «layer», «z», «animation», «light» и «light_color».", "Интерфейс рисуется поверх мира в порядке дерева узлов.")
	}
	return false, nil
}

func validThemeRef(rel string) bool {
	return strings.HasPrefix(rel, uispec.ThemesDir+"/") && strings.HasSuffix(rel, ".vide.json") && uispec.CleanRel(rel)
}

// uiMove is "move ..." on a UI node: it shifts the offsets of a node placed by
// anchors (to is true: moves to (x, y) relative to the parent).
func (h *scriptHost) uiMove(e *Entity, x, y float64, to bool) error {
	if err := checkCoord(x, y); err != nil {
		return err
	}
	if !to {
		cx, _, _ := h.getUIProp(e, vm.PropX)
		cy, _, _ := h.getUIProp(e, vm.PropY)
		x, y = cx.N+x, cy.N+y
	}
	if _, err := h.setUIProp(e, vm.PropX, vm.Num(x)); err != nil {
		return err
	}
	_, err := h.setUIProp(e, vm.PropY, vm.Num(y))
	return err
}
