package worlddata

type ReadOnlyTable[V any] struct {
	byID map[int64]V
	ids  []int64
}

func newReadOnlyTable[V any](values []V, id func(V) int64) ReadOnlyTable[V] {
	table := ReadOnlyTable[V]{
		byID: make(map[int64]V, len(values)),
		ids:  make([]int64, 0, len(values)),
	}
	for _, value := range values {
		key := id(value)
		table.byID[key] = value
		table.ids = append(table.ids, key)
	}
	return table
}

func (t ReadOnlyTable[V]) Get(id int64) (V, bool) {
	value, ok := t.byID[id]
	return value, ok
}

func (t ReadOnlyTable[V]) IDs() []int64 {
	return append([]int64(nil), t.ids...)
}

func (t ReadOnlyTable[V]) All() []V {
	values := make([]V, 0, len(t.ids))
	for _, id := range t.ids {
		values = append(values, t.byID[id])
	}
	return values
}

func (t ReadOnlyTable[V]) Len() int {
	return len(t.ids)
}
