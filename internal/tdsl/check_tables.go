package tdsl

// Таблицы, которые нужны семантической проверке (check*.go).

// vtype — статический тип значения; tyUnknown означает «не знаю», и тогда ничего не сообщается.
type vtype int

const (
	tyUnknown vtype = iota
	tyNum
	tyText
	tyBool
	tyList
	tyDir
	tyObj
	tyNothing
)

var typeNom = map[vtype]string{
	tyNum: "число", tyText: "текст", tyBool: "«да» или «нет»", tyList: "список",
	tyDir: "направление", tyObj: "объект", tyNothing: "«ничего»",
}

var typeAcc = map[vtype]string{
	tyNum: "число", tyText: "текст", tyBool: "значение «да» или «нет»", tyList: "список",
	tyDir: "направление", tyObj: "объект", tyNothing: "«ничего»",
}

var typeIns = map[vtype]string{
	tyNum: "числом", tyText: "текстом", tyBool: "значением «да» или «нет»", tyList: "списком",
	tyDir: "направлением", tyObj: "объектом", tyNothing: "«ничем»",
}

// objectProps — встроенные свойства объекта и их типы.
var objectProps = map[string]vtype{
	"x": tyNum, "y": tyNum, "width": tyNum, "height": tyNum, "angle": tyNum,
	"visible": tyBool, "image": tyText, "tint": tyText, "flip": tyBool,
	"layer": tyNum, "tag": tyText, "name": tyText, "text": tyText, "font_size": tyNum,
	"on_floor": tyBool, "on_wall": tyBool, "on_ceiling": tyBool, "z": tyNum,
	"animation": tyText, "light": tyNum, "light_color": tyText,
}

// propNames — порядок для подсказок.
var propNames = []string{"x", "y", "width", "height", "angle", "visible", "image", "tint", "flip", "layer", "tag", "name", "text", "font_size", "on_floor", "on_wall", "on_ceiling", "z", "animation", "light", "light_color"}

// keywordSet — зарезервированные слова (из справочника, раздел 11).
var keywordSet = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range []string{
		"add", "and", "as", "at", "avoiding", "by", "clear", "destroy", "down", "each", "else",
		"every", "for", "forever", "from", "go", "held", "hide", "if", "in", "is", "key", "left",
		"message", "move", "next", "no", "not", "nothing", "of", "or", "other", "per", "play",
		"print", "released", "remember", "remove", "repeat", "repeating", "restart", "return",
		"right", "round", "scene", "second", "seconds", "self", "send", "shared", "show",
		"shuffle", "slide", "sort", "spawn", "start", "stop", "sound", "music", "times", "to",
		"touch", "turn", "up", "update", "use", "value", "var", "wait", "when", "while", "with",
		"yes", "click", "pressed",
	} {
		m[w] = true
	}
	return m
}()

// builtinSig — сигнатура встроенной функции: допустимое число аргументов, типы и результат.
// tyUnknown в args означает «любой тип».
type builtinSig struct {
	min, max int
	args     []vtype
	ret      vtype
}

var builtins = map[string]builtinSig{
	"abs":      {1, 1, []vtype{tyNum}, tyNum},
	"min":      {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"max":      {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"round":    {1, 1, []vtype{tyNum}, tyNum},
	"floor":    {1, 1, []vtype{tyNum}, tyNum},
	"ceil":     {1, 1, []vtype{tyNum}, tyNum},
	"sqrt":     {1, 1, []vtype{tyNum}, tyNum},
	"sin":      {1, 1, []vtype{tyNum}, tyNum},
	"cos":      {1, 1, []vtype{tyNum}, tyNum},
	"random":   {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"pick":     {1, 1, []vtype{tyList}, tyUnknown},
	"upper":    {1, 1, []vtype{tyText}, tyText},
	"lower":    {1, 1, []vtype{tyText}, tyText},
	"number":   {1, 1, []vtype{tyText}, tyNum},
	"find":     {1, 1, []vtype{tyText}, tyObj},
	"all":      {1, 1, []vtype{tyText}, tyList},
	"count":    {1, 1, []vtype{tyText}, tyNum},
	"exists":   {1, 1, []vtype{tyObj}, tyBool},
	"distance": {2, 2, []vtype{tyObj, tyObj}, tyNum},
	"touching": {1, 2, []vtype{tyUnknown, tyDir}, tyBool},
	"opposite": {1, 1, []vtype{tyDir}, tyDir},
	"recall":   {2, 2, []vtype{tyText, tyUnknown}, tyUnknown},

	"clamp": {3, 3, []vtype{tyNum, tyNum, tyNum}, tyNum},
	"sign":  {1, 1, []vtype{tyNum}, tyNum},
	"lerp":  {3, 3, []vtype{tyNum, tyNum, tyNum}, tyNum},

	// Нижний слой: целые числа, 32-битные слова, порты блок-компьютеров.
	"int":         {1, 1, []vtype{tyNum}, tyNum},
	"bit_and":     {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"bit_or":      {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"bit_xor":     {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"bit_not":     {1, 1, []vtype{tyNum}, tyNum},
	"shift_left":  {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"shift_right": {2, 2, []vtype{tyNum, tyNum}, tyNum},
	"bit_get":     {2, 2, []vtype{tyNum, tyNum}, tyBool},
	"read_port":   {1, 1, []vtype{tyText}, tyNum},
	"write_port":  {2, 2, []vtype{tyText, tyNum}, tyNothing},

	// Игроки (мультиплеер).
	"owner":   {1, 1, []vtype{tyObj}, tyNum},
	"players": {0, 0, nil, tyList},

	// Векторы — списки из 2 или 3 чисел; движение в 3D.
	"vec":           {2, 3, []vtype{tyNum, tyNum, tyNum}, tyList},
	"vec_add":       {2, 2, []vtype{tyList, tyList}, tyList},
	"vec_sub":       {2, 2, []vtype{tyList, tyList}, tyList},
	"vec_scale":     {2, 2, []vtype{tyList, tyNum}, tyList},
	"vec_length":    {1, 1, []vtype{tyList}, tyNum},
	"vec_normalize": {1, 1, []vtype{tyList}, tyList},
	"vec_dot":       {2, 2, []vtype{tyList, tyList}, tyNum},
	"vec_cross":     {2, 2, []vtype{tyList, tyList}, tyList},
	"vec_dir":       {1, 2, []vtype{tyNum, tyNum}, tyList},
	"move_by":       {1, 1, []vtype{tyList}, tyNothing},

	// Свет и камера.
	"set_darkness":  {1, 2, []vtype{tyNum, tyText}, tyNothing},
	"darkness":      {0, 0, nil, tyNum},
	"camera_follow": {1, 1, []vtype{tyObj}, tyNothing},
	"camera_to":     {2, 2, []vtype{tyNum, tyNum}, tyNothing},
}

var builtinNames = []string{
	"abs", "min", "max", "round", "floor", "ceil", "sqrt", "sin", "cos", "random", "pick",
	"upper", "lower", "number", "find", "all", "count", "exists", "distance", "touching",
	"opposite", "recall",
	"clamp", "sign", "lerp",
	"int", "bit_and", "bit_or", "bit_xor", "bit_not", "shift_left", "shift_right", "bit_get",
	"read_port", "write_port", "owner", "players",
	"vec", "vec_add", "vec_sub", "vec_scale", "vec_length", "vec_normalize", "vec_dot", "vec_cross",
	"vec_dir", "move_by", "set_darkness", "darkness", "camera_follow", "camera_to",
}

// softProps — свойства узлов интерфейса (только через точку) и их типы; те же типы
// проверяет VM (vm.softKind).
var softProps = map[string]vtype{
	"value": tyNum, "checked": tyBool, "disabled": tyBool, "selected": tyNum, "focused": tyBool,
	"hovered": tyBool, "scroll": tyNum, "scroll_to": tyNum, "placeholder": tyText, "tooltip": tyText,
	"items": tyList, "variant": tyText, "theme": tyText,
	"current": tyNum, "prefix": tyText, "suffix": tyText, "group": tyText, "split": tyNum,
}
