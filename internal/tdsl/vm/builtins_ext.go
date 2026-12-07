package vm

import (
	"math"

	"github.com/mefoxdev/videruntime/internal/tdsl"
)

// The built-in functions added for ViDE3D and block computers:
//
//   - helpers: clamp, sign, lerp;
//   - the low layer: int and the operations on 32-bit words (bit_and, bit_or,
//     bit_xor, bit_not, shift_left, shift_right, bit_get), and the ports of
//     block computers (read_port, write_port, see Ports);
//   - players: owner, players (see Players);
//   - vectors: vec, vec_add, vec_sub, vec_scale, vec_length, vec_normalize,
//     vec_dot, vec_cross, vec_dir, and move_by, which moves by a vector.
//
// A vector is an ordinary list of 2 or 3 numbers [x, y, z] (a missing z is 0);
// the vector functions always return a new list of 3 numbers. x and y are the
// ground plane (the same axes as in 2D), z is the height.
//
// The arithmetic follows the determinism rules of doc.go: every result is
// wrapped in float64(), and the angles go through SinDeg and CosDeg.

// maxWord is the largest 32-bit word.
const maxWord = 1<<32 - 1

func (t *Task) callBuiltinExt(id int, a []Value, ctx string) (Value, *failure) {
	switch id {
	case bClamp, bLerp:
		for _, v := range a {
			if v.K != KNum {
				return Value{}, wrongKind(ctx, KNum, v)
			}
		}
		if id == bClamp {
			x, lo, hi := a[0].N, a[1].N, a[2].N
			if hi < lo {
				return Value{}, fl(CodeWrongType, ctx+": нижняя граница ("+FormatNum(lo)+") больше верхней ("+FormatNum(hi)+").",
					"Пишите clamp(значение, меньшее, большее), например clamp(hp, 0, 100).")
			}
			return Num(math.Min(math.Max(x, lo), hi)), nil
		}
		// lerp(a, b, t) = a + (b - a) * t
		return Num(float64(a[0].N + float64(float64(a[1].N-a[0].N)*a[2].N))), nil
	case bSign:
		if a[0].K != KNum {
			return Value{}, wrongKind(ctx, KNum, a[0])
		}
		switch x := a[0].N; {
		case x > 0:
			return Num(1), nil
		case x < 0:
			return Num(-1), nil
		}
		return Num(0), nil
	case bInt:
		if a[0].K != KNum {
			return Value{}, wrongKind(ctx, KNum, a[0])
		}
		if f := rangeFailure(ctx, a[0].N); f != nil {
			return Value{}, f
		}
		return Num(math.Trunc(a[0].N)), nil
	case bBitAnd, bBitOr, bBitXor:
		x, f := word(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		y, f := word(ctx, a[1])
		if f != nil {
			return Value{}, f
		}
		switch id {
		case bBitAnd:
			return Num(float64(x & y)), nil
		case bBitOr:
			return Num(float64(x | y)), nil
		}
		return Num(float64(x ^ y)), nil
	case bBitNot:
		x, f := word(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		return Num(float64(^x)), nil
	case bShiftLeft, bShiftRight, bBitGet:
		x, f := word(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		n, f := bitIndex(ctx, a[1])
		if f != nil {
			return Value{}, f
		}
		switch id {
		case bShiftLeft:
			return Num(float64(x << n)), nil
		case bShiftRight:
			return Num(float64(x >> n)), nil
		}
		return Bool(x>>n&1 == 1), nil
	case bReadPort, bWritePort:
		if a[0].K != KText {
			return Value{}, wrongKind(ctx, KText, a[0])
		}
		ph, ok := t.eng.Host.(Ports)
		if !ok {
			return Value{}, fl(CodeUnsupported, "В этом мире нет портов: «"+builtinNames[id]+"» работает только у блок-компьютеров.",
				"Чтобы объекты обменивались данными, используйте «send» и «when message».")
		}
		if id == bReadPort {
			v, err := ph.ReadPort(t.in.self, a[0].S)
			if err != nil {
				return Value{}, hostFailure(err)
			}
			return Num(v), nil
		}
		if a[1].K != KNum {
			return Value{}, wrongKind(ctx, KNum, a[1])
		}
		if f := rangeFailure(ctx, a[1].N); f != nil {
			return Value{}, f
		}
		if err := ph.WritePort(t.in.self, a[0].S, a[1].N); err != nil {
			return Value{}, hostFailure(err)
		}
		return Value{}, nil
	case bOwner:
		switch a[0].K {
		case KNothing:
			return Num(0), nil
		case KObj:
		default:
			return Value{}, wrongKind(ctx, KObj, a[0])
		}
		if ph, ok := t.eng.Host.(Players); ok {
			return Num(float64(ph.Owner(a[0].Obj()))), nil
		}
		return Num(0), nil
	case bPlayers:
		ph, ok := t.eng.Host.(Players)
		if !ok {
			return NewList(), nil
		}
		ids := ph.PlayerIDs()
		if len(ids) > t.eng.Limits.ListItems {
			ids = ids[:t.eng.Limits.ListItems]
		}
		t.cost(len(ids))
		items := make([]Value, len(ids))
		for i, p := range ids {
			items[i] = Num(float64(p))
		}
		return NewList(items...), nil
	case bVec:
		var v [3]float64
		for i, x := range a {
			if x.K != KNum {
				return Value{}, wrongKind(ctx, KNum, x)
			}
			v[i] = x.N
		}
		return vecValue(v), nil
	case bVecAdd, bVecSub, bVecDot, bVecCross:
		u, f := vecArg(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		w, f := vecArg(ctx, a[1])
		if f != nil {
			return Value{}, f
		}
		switch id {
		case bVecAdd:
			return vecValue([3]float64{float64(u[0] + w[0]), float64(u[1] + w[1]), float64(u[2] + w[2])}), nil
		case bVecSub:
			return vecValue([3]float64{float64(u[0] - w[0]), float64(u[1] - w[1]), float64(u[2] - w[2])}), nil
		case bVecDot:
			return Num(dot3(u, w)), nil
		}
		return vecValue([3]float64{
			float64(float64(u[1]*w[2]) - float64(u[2]*w[1])),
			float64(float64(u[2]*w[0]) - float64(u[0]*w[2])),
			float64(float64(u[0]*w[1]) - float64(u[1]*w[0])),
		}), nil
	case bVecScale:
		u, f := vecArg(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		if a[1].K != KNum {
			return Value{}, wrongKind(ctx, KNum, a[1])
		}
		k := a[1].N
		return vecValue([3]float64{float64(u[0] * k), float64(u[1] * k), float64(u[2] * k)}), nil
	case bVecLength, bVecNormalize:
		u, f := vecArg(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		l := math.Sqrt(dot3(u, u))
		if id == bVecLength {
			return Num(l), nil
		}
		if l == 0 || math.IsInf(l, 0) || math.IsNaN(l) {
			return vecValue([3]float64{}), nil // no direction
		}
		return vecValue([3]float64{float64(u[0] / l), float64(u[1] / l), float64(u[2] / l)}), nil
	case bVecDir:
		var ang [2]float64
		for i, x := range a {
			if x.K != KNum {
				return Value{}, wrongKind(ctx, KNum, x)
			}
			if f := rangeFailure(ctx, x.N); f != nil {
				return Value{}, f
			}
			ang[i] = x.N
		}
		yaw, pitch := ang[0], ang[1]
		cp := CosDeg(pitch)
		return vecValue([3]float64{float64(cp * CosDeg(yaw)), float64(cp * SinDeg(yaw)), SinDeg(pitch)}), nil
	case bMoveBy:
		u, f := vecArg(ctx, a[0])
		if f != nil {
			return Value{}, f
		}
		for _, c := range u {
			if f := rangeFailure(ctx, c); f != nil {
				return Value{}, f
			}
		}
		if u[0] != 0 || u[1] != 0 {
			if err := t.eng.Host.MoveBy(t.in.self, u[0], u[1]); err != nil {
				return Value{}, hostFailure(err)
			}
		}
		if u[2] != 0 {
			z, err := t.eng.Host.GetProp(t.in.self, PropZ)
			if err != nil {
				return Value{}, hostFailure(err)
			}
			nz := float64(z.N + u[2])
			if f := rangeFailure(ctx, nz); f != nil {
				return Value{}, f
			}
			if err := t.eng.Host.SetProp(t.in.self, PropZ, Num(nz)); err != nil {
				return Value{}, hostFailure(err)
			}
		}
		return Value{}, nil
	case bSetDarkness, bDarkness:
		lh, ok := t.eng.Host.(Lighting)
		if !ok {
			if id == bDarkness {
				return Num(0), nil
			}
			return Value{}, fl(CodeUnsupported, "В этом мире нет освещения.", "")
		}
		if id == bDarkness {
			return Num(lh.Darkness()), nil
		}
		if a[0].K != KNum {
			return Value{}, wrongKind(ctx, KNum, a[0])
		}
		col := ""
		if len(a) > 1 {
			if a[1].K != KText {
				return Value{}, wrongKind(ctx, KText, a[1])
			}
			col = a[1].S
		}
		if err := lh.SetDarkness(a[0].N, col); err != nil {
			return Value{}, hostFailure(err)
		}
		return Value{}, nil
	case bCameraFollow, bCameraTo:
		ch, ok := t.eng.Host.(Camera)
		if !ok {
			return Value{}, fl(CodeUnsupported, "В этом мире нет камеры.", "")
		}
		if id == bCameraFollow {
			switch a[0].K {
			case KNothing:
				return Value{}, hostFailure(ErrGone)
			case KObj:
			default:
				return Value{}, wrongKind(ctx, KObj, a[0])
			}
			if err := ch.CameraFollow(t.in.self, a[0].Obj()); err != nil {
				return Value{}, hostFailure(err)
			}
			return Value{}, nil
		}
		for _, v := range a {
			if v.K != KNum {
				return Value{}, wrongKind(ctx, KNum, v)
			}
			if f := rangeFailure(ctx, v.N); f != nil {
				return Value{}, f
			}
		}
		if err := ch.CameraTo(t.in.self, a[0].N, a[1].N); err != nil {
			return Value{}, hostFailure(err)
		}
		return Value{}, nil
	}
	return Value{}, fl(CodeUnsupported, "Неизвестная функция.", "")
}

// word reads a 32-bit word: a whole number from 0 to 4294967295.
func word(ctx string, v Value) (uint32, *failure) {
	if v.K != KNum {
		return 0, wrongKind(ctx, KNum, v)
	}
	x := v.N
	if x != math.Trunc(x) || x < 0 || x > maxWord {
		return 0, fl(CodeWrongType, ctx+": нужно целое число от 0 до 4294967295 (32 бита), а тут "+FormatNum(x)+".",
			"Дробную часть отбрасывает «int(...)», а отрицательные числа в битовых операциях не используются.")
	}
	return uint32(x), nil
}

// bitIndex reads the number of a bit or the size of a shift: 0 to 31.
func bitIndex(ctx string, v Value) (uint, *failure) {
	if v.K != KNum {
		return 0, wrongKind(ctx, KNum, v)
	}
	n := v.N
	if n != math.Trunc(n) || n < 0 || n > 31 {
		return 0, fl(CodeWrongType, ctx+": номер бита или сдвиг — целое число от 0 до 31, а тут "+FormatNum(n)+".", "")
	}
	return uint(n), nil
}

// vecArg reads a vector: a list of 2 or 3 numbers (z is 0 when missing).
func vecArg(ctx string, v Value) ([3]float64, *failure) {
	var out [3]float64
	if v.K != KList {
		return out, fl(CodeWrongType, ctx+": ожидается вектор — список из 2 или 3 чисел, например vec(1, 0, 0), а тут "+kindNom[v.K]+".", "")
	}
	items := v.L.Items
	if len(items) != 2 && len(items) != 3 {
		return out, fl(CodeWrongType, ctx+": в векторе должно быть 2 или 3 числа, а в списке их "+FormatNum(float64(len(items)))+".",
			"Вектор делают так: vec(x, y, z).")
	}
	for i, x := range items {
		if x.K != KNum {
			return out, fl(CodeWrongType, ctx+": в векторе должны быть только числа, а тут "+kindNom[x.K]+".", "")
		}
		out[i] = x.N
	}
	return out, nil
}

func vecValue(v [3]float64) Value { return NewList(Num(v[0]), Num(v[1]), Num(v[2])) }

func dot3(u, w [3]float64) float64 {
	return float64(float64(float64(u[0]*w[0])+float64(u[1]*w[1])) + float64(u[2]*w[2]))
}

// key is the state of a key for the object self: the input of the player that
// owns it when the host has players (a multiplayer server), otherwise the
// keyboard of this computer (Host.Key).
func (e *Engine) key(self ObjID, name string, st tdsl.KeyState) bool {
	if ph, ok := e.Host.(Players); ok {
		if p := ph.Owner(self); p != 0 {
			return ph.PlayerKey(p, name, st)
		}
	}
	return e.Host.Key(name, st)
}
