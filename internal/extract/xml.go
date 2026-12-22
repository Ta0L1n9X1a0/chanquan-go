package extract

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

type (
	xmlStartElement = xml.StartElement
	xmlEndElement   = xml.EndElement
	xmlCharData     = xml.CharData
)

func newXMLDecoder(r io.Reader) *xml.Decoder { return xml.NewDecoder(r) }

// xnode 是 document.xml 的最小元素树（属性键取 local name）。
type xnode struct {
	local    string
	attrs    map[string]string
	text     strings.Builder
	children []*xnode
}

// parseXMLTree 把 XML 读成元素树；对应 Python 侧先取整棵树再解释的用法。
func parseXMLTree(r io.Reader) (*xnode, error) {
	dec := xml.NewDecoder(r)
	var stack []*xnode
	var root *xnode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{local: t.Name.Local, attrs: make(map[string]string, len(t.Attr))}
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
			}
			if len(stack) == 0 {
				root = n
			} else {
				top := stack[len(stack)-1]
				top.children = append(top.children, n)
			}
			stack = append(stack, n)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return root, nil
}

func findChild(n *xnode, local string) *xnode {
	for _, c := range n.children {
		if c.local == local {
			return c
		}
	}
	return nil
}

func parseIntDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
