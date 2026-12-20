package slicesx

import "slices"

// 替换元素
func SliceReplaceItems[T comparable](s []T, m map[T]T) []T {
	_s := slices.Clone(s)
	for i, e := range _s {
		if _e, ok := m[e]; ok {
			_s[i] = _e
		}
	}
	return _s
}

// 去重
func SliceUnique[T comparable](s []T) []T {
	set := make(map[T]struct{})
	_s := make([]T, 0)
	for _, v := range s {
		if _, ok := set[v]; !ok {
			set[v] = struct{}{}
			_s = append(_s, v)
		}
	}
	return _s
}

// 过滤后去重
func SliceFilterUnique[T comparable](s []T, keep func(T) bool) []T {
	set := make(map[T]struct{})
	_s := make([]T, 0, len(s))
	for _, v := range s {
		if keep != nil && !keep(v) {
			continue
		}
		if _, ok := set[v]; ok {
			continue
		}
		set[v] = struct{}{}
		_s = append(_s, v)
	}
	return _s
}

// 求交集
func SliceIntersect[T comparable](a []T, b []T) []T {
	l := 0
	if len(a) >= len(b) {
		l = len(b)
	} else {
		l = len(a)
	}
	s := make([]T, 0, l)
	if l > 0 {
		set := make(map[T]struct{})
		for _, i := range a {
			set[i] = struct{}{}
		}
		for _, i := range b {
			if _, ok := set[i]; ok {
				s = append(s, i)
			}
		}
	}
	return s
}

// Product 返回多个切片的笛卡尔积
// 如果任意一个子切片为空，则返回空结果
// Example: Product([][]int{{1,2}, {3,4}}) -> [[1,3], [1,4], [2,3], [2,4]]
func SliceProduct[T any](sets ...[]T) [][]T {
	if len(sets) == 0 {
		return nil
	}
	// 任意一个子切片为空，笛卡尔积为空
	for _, set := range sets {
		if len(set) == 0 {
			return nil
		}
	}

	res := [][]T{{}} // 初始组合: 一个空切片
	for _, set := range sets {
		var tmp [][]T
		for _, r := range res {
			for _, v := range set {
				// 生成新组合，避免修改原切片
				newCombo := append(append([]T{}, r...), v)
				tmp = append(tmp, newCombo)
			}
		}
		res = tmp
	}
	return res
}
