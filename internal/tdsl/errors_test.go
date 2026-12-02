package tdsl

import (
	"strings"
	"testing"
)

// wantError проверяет, что разбор src даёт ровно одну ошибку с заданными полями.
func wantError(t *testing.T, src, code string, line, col, endCol int, msgPart, hint string) *Error {
	t.Helper()
	_, errs := Parse(src)
	if len(errs) != 1 {
		t.Fatalf("ожидалась одна ошибка, получено %d: %v", len(errs), errs)
	}
	e := errs[0]
	if e.Code != code || e.Line != line || e.Col != col || e.EndCol != endCol {
		t.Errorf("получено %s %d:%d-%d, ожидалось %s %d:%d-%d (%s)", e.Code, e.Line, e.Col, e.EndCol, code, line, col, endCol, e.Message)
	}
	if !strings.Contains(e.Message, msgPart) {
		t.Errorf("сообщение %q не содержит %q", e.Message, msgPart)
	}
	if e.Hint != hint {
		t.Errorf("подсказка %q, ожидалась %q", e.Hint, hint)
	}
	return e
}

func TestTD001(t *testing.T) {
	// два Tab сразу: сдвиг на два уровня
	wantError(t, "when start\n\t\tprint 1\n", "TD001", 2, 1, 3, "лишний Tab", "Здесь можно сдвинуться только на один Tab относительно предыдущей строки.")
	// Tab там, где блок не открывался
	wantError(t, "var a = 1\n\tvar b = 2\n", "TD001", 2, 1, 2, "Неверный отступ", "Сдвигать нужно только строки внутри when, to, if, repeat, while и for.")
}

func TestTabIndentOK(t *testing.T) {
	src := "when start\n\tif yes\n\t\tprint 1\n\telse\n\t\tprint 2\n\tprint 3\nwhen update\n\tprint 4\n"
	script, errs := Parse(src)
	if len(errs) != 0 {
		t.Fatalf("ошибки: %v", errs)
	}
	if len(script.Items) != 2 {
		t.Fatalf("структура: %d", len(script.Items))
	}
}

const spaceHint = "Отступ делается табуляцией (Tab), не пробелами"

func TestTD002(t *testing.T) {
	// пробелы вместо Tab: одна ошибка на строку, на самих пробелах
	wantError(t, "when start\n  print 1\n", "TD002", 2, 1, 3, "Пробелы в отступе", spaceHint)
	// пробелы после Tab: ошибка стоит на пробелах
	wantError(t, "when start\n\t  print 1\n", "TD002", 2, 2, 4, "Пробелы в отступе", spaceHint)
	// строка на пробелах среди строк на Tab
	wantError(t, "when start\n\tprint 1\n  print 2\n", "TD002", 3, 1, 3, "Пробелы в отступе", spaceHint)
	// выравнивание комментариев и пустых строк отступом не считается
	if _, errs := Parse("# c\n  # c\n  \nwhen start\n\tprint 1\n"); len(errs) != 0 {
		t.Errorf("ошибки: %v", errs)
	}
}

// Файл, целиком написанный пробелами: ровно одна TD002 на каждую строку с отступом
// и никаких других ошибок.
func TestSpaceIndentNoCascade(t *testing.T) {
	src := "var hp = 3\nwhen start\n  if hp is 3\n    print 1\n    print 2\n  else\n    print 3\n  print 4\nto f(a)\n  repeat 2 times\n   print a\n     print a\nwhen update\n \tprint 1\n"
	_, errs := Parse(src)
	want := []int{3, 4, 5, 6, 7, 8, 10, 11, 12, 14}
	if len(errs) != len(want) {
		t.Fatalf("ожидалось %d ошибок, получено %v", len(want), errs)
	}
	for i, e := range errs {
		if e.Code != "TD002" || e.Line != want[i] || e.Hint != spaceHint {
			t.Errorf("ошибка %d: %+v", i, e)
		}
	}
}

func TestErrorFormatTabColumns(t *testing.T) {
	// Tab в отступе рисуется как 2 пробела, подчёркивание встаёт под нужный символ
	src := "when start\n\tprint 1 2\n"
	_, errs := Parse(src)
	if len(errs) != 1 {
		t.Fatalf("ошибки: %v", errs)
	}
	if errs[0].Col != 10 { // столбец в символах: Tab = 1
		t.Fatalf("Col = %d, ожидалось 10", errs[0].Col)
	}
	out := errs[0].Format(src)
	if !strings.Contains(out, "      print 1 2\n") && !strings.Contains(out, "    "+"  print 1 2\n") {
		t.Errorf("Tab не раскрыт в 2 пробела:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	var quote, marks string
	for i, ln := range lines {
		if strings.Contains(ln, "print 1 2") {
			quote, marks = ln, lines[i+1]
		}
	}
	idx := strings.Index(marks, "^")
	if idx < 0 || idx != strings.Index(quote, "2") {
		t.Errorf("подчёркивание не под «2»:\n%s\n%s", quote, marks)
	}
}

func TestTD003(t *testing.T) {
	wantError(t, "when start\n\tprint \"привет\n", "TD003", 2, 8, 15, "Не закрыта кавычка", "Добавьте « \" » в конце текста.")
}

func TestTD004(t *testing.T) {
	// опечатка в направлении сообщается проверкой (Check): имя может быть переменной
	src := "when start\n\tmove rigth by 5\n"
	script, perrs := Parse(src)
	if len(perrs) != 0 {
		t.Fatalf("парсер не должен ругаться на направление: %v", perrs)
	}
	errs := Check(script, nil)
	if len(errs) != 1 {
		t.Fatalf("ожидалась одна ошибка, получено %v", errs)
	}
	e := errs[0]
	if e.Code != "TD004" || e.Line != 2 || e.Col != 7 || e.EndCol != 12 ||
		e.Message != "Я не знаю направления «rigth»." || e.Hint != "Может быть, вы хотели «right»?" {
		t.Fatalf("неверная ошибка: %+v", e)
	}
	want := "Проблема в hero.tdsl, строка 2 (TD004):\n\n" +
		"      move rigth by 5\n" +
		"           ^^^^^\n" +
		"Я не знаю направления «rigth». Может быть, вы хотели «right»?\n"
	e.File = "hero.tdsl"
	if got := e.Format(src); got != want {
		t.Errorf("Format:\n%s\nожидалось:\n%s", got, want)
	}
	// опечатка в команде, событии и слове верхнего уровня
	wantError(t, "when start\n\tpritn \"x\"\n", "TD004", 2, 2, 7, "Не знаю слова «pritn»", "Может быть, вы хотели «print»?")
	wantError(t, "when strat\n\tprint 1\n", "TD004", 1, 6, 11, "Не знаю такого события", "Может быть, вы хотели «start»?")
	wantError(t, "When start\n\tprint 1\n", "TD004", 1, 1, 5, "Не знаю слова «When»", "Может быть, вы хотели «when»?")
	wantError(t, "when key space pressd\n\tprint 1\n", "TD004", 1, 16, 22, "Не знаю слова «pressd»", "Может быть, вы хотели «pressed»?")
}

func TestTD005(t *testing.T) {
	e := wantError(t, "when start\n\tmove right 5\n", "TD005", 2, 13, 14, "Ожидалось слово «by»: например `move right by 5`.", "")
	want := "Проблема в строке 2 (TD005):\n\n" +
		"      move right 5\n" +
		"                 ^\n" +
		"Ожидалось слово «by»: например `move right by 5`.\n"
	if got := e.Format("when start\n\tmove right 5\n"); got != want {
		t.Errorf("Format:\n%s\nожидалось:\n%s", got, want)
	}
	// условие без продолжения: нет блока
	wantError(t, "when start\n\tif lives\n", "TD005", 2, 10, 11, "Ожидался блок", "")
	// пустое выражение
	wantError(t, "when start\n\tprint\n", "TD005", 2, 7, 8, "ожидалось значение", "")
	// равенство знаком «=»
	wantError(t, "when start\n\tif a = 1\n\t\tprint 1\n", "TD005", 2, 7, 8, "Знак «=» бывает только в присваивании", "Чтобы сравнить значения, используйте слово «is»: if lives is 0")
}

func TestTD006(t *testing.T) {
	wantError(t, "when start\n\tprint min(a, b\n", "TD006", 2, 11, 12, "Не закрыта скобка «(»", "Добавьте «)».")
	// незакрытая скобка не «съедает» остальной файл
	_, errs := Parse("when start\n\tprint min(a, b\n\tprint 2\nwhen update\n\tprint 3\n")
	if len(errs) != 1 || errs[0].Code != "TD006" {
		t.Errorf("ожидалась одна TD006, получено %v", errs)
	}
	wantError(t, "when start\n\tprint a)\n", "TD006", 2, 9, 10, "Лишняя закрывающая скобка", "Уберите её или добавьте открывающую.")
	wantError(t, "when start\n\tprint [1, 2)\n", "TD006", 2, 13, 14, "закрыта не той скобкой", "")
}

func TestMultipleErrors(t *testing.T) {
	src := "when start\n\tpritm 5\n\tpritn 1\n\tprint 2\nwhen strat\n\tprint 3\n"
	_, errs := Parse(src)
	if len(errs) != 3 {
		t.Fatalf("ожидалось 3 ошибки, получено %v", errs)
	}
	for i, line := range []int{2, 3, 5} {
		if errs[i].Line != line {
			t.Errorf("ошибка %d на строке %d, ожидалась %d", i, errs[i].Line, line)
		}
	}
}

func TestErrorLimit(t *testing.T) {
	src := "when start\n" + strings.Repeat("\tpritn 1\n", 100)
	_, errs := Parse(src)
	if len(errs) != maxErrors {
		t.Errorf("ожидалось %d ошибок, получено %d", maxErrors, len(errs))
	}
}

func TestDepthLimit(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 200; i++ {
		b.WriteString(strings.Repeat("\t", i) + "if yes\n")
	}
	b.WriteString(strings.Repeat("\t", 200) + "print 1\n")
	_, errs := Parse("when start\n" + indentAll(b.String()))
	if len(errs) == 0 || !strings.Contains(errs[len(errs)-1].Message, "глубокая вложенность") {
		t.Errorf("ожидалась ошибка глубины, получено %v", errs)
	}
	_, errs = Parse("when start\n\tprint " + strings.Repeat("(", 500) + "1" + strings.Repeat(")", 500) + "\n")
	if len(errs) == 0 {
		t.Error("ожидалась ошибка глубины выражения")
	}
}

func indentAll(s string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i := range lines {
		lines[i] = "\t" + lines[i]
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestSuggest(t *testing.T) {
	cases := []struct {
		word string
		want string
	}{
		{"rigth", "right"}, {"Left", "left"}, {"lft", "left"}, {"UP", "up"}, {"xyz", ""}, {"dwon", "down"},
	}
	for _, c := range cases {
		if got := suggest(c.word, directions, 2); got != c.want {
			t.Errorf("suggest(%q) = %q, ожидалось %q", c.word, got, c.want)
		}
	}
}
