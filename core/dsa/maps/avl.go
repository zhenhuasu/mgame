package maps

type avlNode[K comparable, V any] struct {
	key    K
	value  V
	left   *avlNode[K, V]
	right  *avlNode[K, V]
	height int
	size   int
}

func avlHeight[K comparable, V any](n *avlNode[K, V]) int {
	if n == nil {
		return 0
	}
	return n.height
}

func avlSize[K comparable, V any](n *avlNode[K, V]) int {
	if n == nil {
		return 0
	}
	return n.size
}

func avlUpdate[K comparable, V any](n *avlNode[K, V]) {
	n.height = 1 + max(avlHeight(n.left), avlHeight(n.right))
	n.size = 1 + avlSize(n.left) + avlSize(n.right)
}

func avlRotateLeft[K comparable, V any](n *avlNode[K, V]) *avlNode[K, V] {
	r := n.right
	n.right = r.left
	r.left = n
	avlUpdate(n)
	avlUpdate(r)
	return r
}

func avlRotateRight[K comparable, V any](n *avlNode[K, V]) *avlNode[K, V] {
	l := n.left
	n.left = l.right
	l.right = n
	avlUpdate(n)
	avlUpdate(l)
	return l
}

func avlRebalance[K comparable, V any](n *avlNode[K, V]) *avlNode[K, V] {
	if n == nil {
		return nil
	}

	avlUpdate(n)
	balance := avlHeight(n.left) - avlHeight(n.right)
	if balance > 1 {
		if avlHeight(n.left.left) < avlHeight(n.left.right) {
			n.left = avlRotateLeft(n.left)
		}
		return avlRotateRight(n)
	}
	if balance < -1 {
		if avlHeight(n.right.right) < avlHeight(n.right.left) {
			n.right = avlRotateRight(n.right)
		}
		return avlRotateLeft(n)
	}
	return n
}
