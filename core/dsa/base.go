package dsa

type Iterable[T any] interface {
	Range(f func(T) bool)
}

func ForEach[T any](it Iterable[T], f func(T)) {
	it.Range(func(t T) bool {
		f(t)
		return true
	})
}

type WithSize interface {
	Size() int
}
