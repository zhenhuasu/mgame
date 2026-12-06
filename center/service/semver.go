package service

import (
	"errors"
	"strconv"
	"strings"
)

// ErrInvalidVersion 版本号不是合法的数字点分格式。
var ErrInvalidVersion = errors.New("invalid version")

// CompareVersion 比较两个数字点分版本号（支持 v 前缀与 -prerelease）。
// 返回 -1/0/1；格式非法返回 ErrInvalidVersion。
func CompareVersion(a, b string) (int, error) {
	an, ap, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	bn, bp, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	n := len(an)
	if len(bn) > n {
		n = len(bn)
	}
	for i := 0; i < n; i++ {
		av := int64(0)
		if i < len(an) {
			av = an[i]
		}
		bv := int64(0)
		if i < len(bn) {
			bv = bn[i]
		}
		if av < bv {
			return -1, nil
		}
		if av > bv {
			return 1, nil
		}
	}
	if ap == bp {
		return 0, nil
	}
	if ap == "" {
		return 1, nil
	}
	if bp == "" {
		return -1, nil
	}
	if ap < bp {
		return -1, nil
	}
	return 1, nil
}

func parseVersion(v string) ([]int64, string, error) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if v == "" {
		return nil, "", ErrInvalidVersion
	}
	core := v
	pre := ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		core = v[:i]
		pre = v[i+1:]
	}
	parts := strings.Split(core, ".")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			return nil, "", ErrInvalidVersion
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 {
			return nil, "", ErrInvalidVersion
		}
		out = append(out, n)
	}
	return out, pre, nil
}
