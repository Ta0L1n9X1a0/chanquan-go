//go:build !embedpoppler

package extract

import "errors"

var errNoEmbeddedPoppler = errors.New("no embedded poppler")

// 未以 embedpoppler 标签构建时，无内嵌 poppler（依赖 PATH 或便携目录）。
func embeddedPopplerDir() (string, error) { return "", errNoEmbeddedPoppler }
