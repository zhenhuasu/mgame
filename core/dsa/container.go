package dsa

type Container[T any] interface {
	WithSize
	Iterable[T]

	Empty() bool

	Add(...T)
	Clear()
}
