package contract

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouteIndexMatching(t *testing.T) {
	var index RouteIndex[string]
	for _, route := range []struct{ method, path, value string }{
		{"GET", "/api/v1/items/{id}/details/read", "details"},
		{"GET", "/api/v1/items/boxed/{sku}/data", "boxed"},
		{"GET", "/api/v1/items/café.json", "menu"},
		{"GET", "/api/v1/{section}/status", "status"},
		{"POST", "/api/v1/items/{item}", "create"},
	} {
		if err := index.Add(route.method, route.path, route.value); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		method, path, want string
		fields             map[string]string
	}{
		{"GET", "/api/v1/items/boxed/details/read", "details", map[string]string{"id": "boxed"}},
		{"GET", "/api/v1/items/boxed/C-101/data", "boxed", map[string]string{"sku": "C-101"}},
		{"GET", "/api/v1/items/%E7%94%B2/details/read?q=1", "details", map[string]string{"id": "甲"}},
		{"GET", "/api/v1/items/caf%C3%A9.json", "menu", nil},
		{"GET", "/api/v1/items/%63af%C3%A9.json", "menu", nil},
		{"GET", "/api/v1/items/A%2BB/details/read", "details", map[string]string{"id": "A+B"}},
		{"POST", "/api/v1/items/two", "create", map[string]string{"item": "two"}},
		{"GET", "/api/api/v1/status", "", nil},
		{"GET", "/api/%61pi/status", "", nil},
		{"GET", "/api/v1/items//details/read", "", nil},
		{"GET", "/api/v1/items/1/details/read/", "", nil},
		{"GET", "/api/v1/items/%2E%2E/details/read", "", nil},
		{"GET", "/api/v1/items/one%2Ftwo/details/read", "", nil},
		{"GET", "/api/v1/items/%FF/details/read", "", nil},
		{"HEAD", "/api/v1/items/boxed/details/read", "", nil},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			value, fields, ok := index.Match(httptest.NewRequest(tc.method, tc.path, nil))
			if ok != (tc.want != "") || value != tc.want || !maps.Equal(tc.fields, fields) {
				t.Fatalf("match = %q, %v, %t, want %q and %v", value, fields, ok, tc.want, tc.fields)
			}
		})
	}
}

func TestRouteIndexOverlapParity(t *testing.T) {
	paths := []string{"/api/v1/a", "/api/v1/{one}", "/api/v1/a/b", "/api/v1/a/c", "/api/v1/a/{two}", "/api/v1/{one}/b", "/api/v1/{one}/c", "/api/v1/{one}/{two}"}
	for _, left := range paths {
		for _, right := range paths {
			var index RouteIndex[string]
			if err := index.Add(http.MethodGet, left, left); err != nil {
				t.Fatal(err)
			}
			if err := index.Add(http.MethodPost, right, right); err != nil {
				t.Fatalf("methods collided for %q and %q: %v", left, right, err)
			}
			err := index.Add(http.MethodGet, right, right)
			wantOverlap := Overlaps(Route{Method: http.MethodGet, Path: left}, Route{Method: http.MethodGet, Path: right})
			var conflict *RouteConflict
			if wantOverlap && (!errors.As(err, &conflict) || conflict.Path != left) || !wantOverlap && err != nil {
				t.Fatalf("want overlap %t for %q and %q, got %v", wantOverlap, left, right, err)
			}
		}
	}
}

func BenchmarkRouteIndexMatch(b *testing.B) {
	for _, count := range []int{10, 100, 1000, 5000} {
		var index RouteIndex[int]
		for i := range count {
			if err := index.Add(http.MethodGet, fmt.Sprintf("/api/v1/items%d/{id}", i), i); err != nil {
				b.Fatal(err)
			}
		}
		for _, ordinal := range []int{0, count - 1, count} {
			request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/items%d/42", ordinal), nil)
			b.Run(fmt.Sprintf("%d/target%d", count, ordinal), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					value, _, ok := index.Match(request)
					if ok != (ordinal < count) || (ok && value != ordinal) {
						b.Fatal("unexpected match")
					}
				}
			})
		}
	}
}
