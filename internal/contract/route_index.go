package contract

import (
	"net/http"
	"net/url"
	"strings"
)

// RouteIndex indexes an unambiguous set of public paths. Build it before
// publishing it to readers. A zero index accepts routes and matches nothing.
type RouteIndex[T any] struct {
	methods map[string]*methodRoutes[T]
}

type methodRoutes[T any] struct {
	byDepth map[int]*routeNode[T]
	static  map[string]*routeEntry[T]
}

type routeNode[T any] struct {
	literals  map[string]*routeNode[T]
	parameter *routeNode[T]
	entry     *routeEntry[T]
}

type routeEntry[T any] struct {
	path       string
	value      T
	parameters []routeParameter
}

type routeParameter struct {
	name  string
	index int
}

// RouteConflict identifies an earlier path that accepts a request also
// accepted by the proposed path for the same method.
type RouteConflict struct{ Path string }

func (e *RouteConflict) Error() string { return "overlapping public routes" }

func (index *RouteIndex[T]) Add(method, path string, value T) error {
	segments, err := businessAPIPattern(path)
	if err != nil {
		return err
	}
	return index.add(method, path, value, segments)
}

// AddInbound indexes a literal endpoint in the separate webhook namespace.
func (index *RouteIndex[T]) AddInbound(method, path string, value T) error {
	segments, err := inboundPattern(path)
	if err != nil {
		return err
	}
	return index.add(method, path, value, segments)
}

func (index *RouteIndex[T]) add(method, path string, value T, segments []string) error {
	if index.methods == nil {
		index.methods = make(map[string]*methodRoutes[T])
	}
	paths := index.methods[method]
	if paths == nil {
		paths = &methodRoutes[T]{byDepth: make(map[int]*routeNode[T])}
		index.methods[method] = paths
	}
	root := paths.byDepth[len(segments)]
	if root == nil {
		root = &routeNode[T]{}
		paths.byDepth[len(segments)] = root
	}
	if existing := root.overlap(segments); existing != nil {
		return &RouteConflict{Path: existing.path}
	}
	node := root
	entry := &routeEntry[T]{path: path, value: value}
	for i, segment := range segments {
		if name, parameter := strings.CutPrefix(segment, "{"); parameter {
			entry.parameters = append(entry.parameters, routeParameter{name[:len(name)-1], i})
			if node.parameter == nil {
				node.parameter = &routeNode[T]{}
			}
			node = node.parameter
			continue
		}
		child := node.literals[segment]
		if child == nil {
			child = &routeNode[T]{}
			if node.literals == nil {
				node.literals = make(map[string]*routeNode[T])
			}
			node.literals[segment] = child
		}
		node = child
	}
	node.entry = entry
	if len(entry.parameters) == 0 {
		if paths.static == nil {
			paths.static = make(map[string]*routeEntry[T])
		}
		paths.static[path] = entry
	}
	return nil
}

func (node *routeNode[T]) overlap(segments []string) *routeEntry[T] {
	if node == nil {
		return nil
	}
	if len(segments) == 0 {
		return node.entry
	}
	if entry := node.parameter.overlap(segments[1:]); entry != nil {
		return entry
	}
	if !strings.HasPrefix(segments[0], "{") {
		return node.literals[segments[0]].overlap(segments[1:])
	}
	var first *routeEntry[T]
	for _, child := range node.literals {
		if entry := child.overlap(segments[1:]); entry != nil && (first == nil || entry.path < first.path) {
			first = entry
		}
	}
	return first
}

func (index *RouteIndex[T]) Match(request *http.Request) (value T, parameters map[string]string, ok bool) {
	if !HasBusinessAPIPrefix(request.URL.EscapedPath()) {
		return value, nil, false
	}
	return index.match(request, true)
}

// MatchInbound resolves an endpoint without applying business version rules.
func (index *RouteIndex[T]) MatchInbound(request *http.Request) (value T, parameters map[string]string, ok bool) {
	return index.match(request, false)
}

func (index *RouteIndex[T]) match(request *http.Request, business bool) (value T, parameters map[string]string, ok bool) {
	paths := index.methods[request.Method]
	if paths == nil {
		return value, nil, false
	}
	if request.URL.RawPath == "" {
		if entry := paths.static[request.URL.Path]; entry != nil {
			return entry.value, nil, true
		}
	}
	path := strings.TrimPrefix(request.URL.EscapedPath(), "/")
	root := paths.byDepth[strings.Count(path, "/")+1]
	if root == nil {
		return value, nil, false
	}
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		if err != nil || !Segment(decoded) || business && i >= 2 && reservedBusinessSegment(decoded, i == 2) {
			return value, nil, false
		}
		segments[i] = decoded
	}
	entry := root.match(segments)
	if entry == nil {
		return value, nil, false
	}
	if len(entry.parameters) != 0 {
		parameters = make(map[string]string, len(entry.parameters))
		for _, parameter := range entry.parameters {
			parameters[parameter.name] = segments[parameter.index]
		}
	}
	return entry.value, parameters, true
}

func (node *routeNode[T]) match(segments []string) *routeEntry[T] {
	if node == nil {
		return nil
	}
	if len(segments) == 0 {
		return node.entry
	}
	if entry := node.literals[segments[0]].match(segments[1:]); entry != nil {
		return entry
	}
	return node.parameter.match(segments[1:])
}
