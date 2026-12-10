package dsa

import (
	"fmt"
)

// RMap 是只读 Map 接口。
type RMap[K comparable, V any] interface {
	Empty() bool
	Size() int
	HasKey(K) bool
	Keys() []K

	Load(K) (V, bool)
	Get(K) V
	// Range 遍历所有键值对；f 返回 false 时停止遍历。
	Range(func(K, V) bool)
	Dump() map[K]V

	fmt.Stringer
}

type Map[K comparable, V any] interface {
	RMap[K, V]
	Store(k K, v V)
	Delete(K)
	Clear()
}

type SafeMap[K comparable, V any] interface {
	Map[K, V]
	LoadOrStore(k K, v V) (V, bool)
	LoadAndDelete(k K) (V, bool)
	Raise() Map[K, V]
}

type NavigableMap[K comparable, V any] interface {
	Map[K, V]

	RangeTail(k K, f func(V) bool)
	FirstKey() (key K, ok bool)
	LastKey() (key K, ok bool)
	Floor(k K) (key K, value V, ok bool)
	Ceiling(k K) (key K, value V, ok bool)

	PrettyString() string
}

type RankMap[K comparable, V any] interface {
	NavigableMap[K, V]

	FindNth(n int) (k K, v V, ok bool)
	Forecast(k K) (n int, exist bool)
}
