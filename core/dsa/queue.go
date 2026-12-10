package dsa

type Queue[T any] interface {
	Container[T]

	PushLast(T)
	PeekFirst() (T, bool)
	PollFirst() (T, bool)
	RemoveFirst()
}
