package ui

import "testing"

func TestPaginate(t *testing.T) {
	tests := []struct {
		name                           string
		total, page                    int
		wantPage, wantPages, wantStart int
		wantEnd                        int
	}{
		{"empty", 0, 0, 0, 1, 0, 0},
		{"first page", 25, 0, 0, 3, 0, 10},
		{"last page is short", 25, 2, 2, 3, 20, 25},
		{"gone page becomes the last", 25, 7, 2, 3, 20, 25},
		{"negative page becomes the first", 25, -1, 0, 3, 0, 10},
		{"exact pages", 20, 1, 1, 2, 10, 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, pages, start, end := Paginate(tt.total, tt.page)
			if page != tt.wantPage || pages != tt.wantPages || start != tt.wantStart || end != tt.wantEnd {
				t.Errorf("Paginate(%d, %d) = %d, %d, %d, %d, want %d, %d, %d, %d", tt.total, tt.page, page, pages, start, end, tt.wantPage, tt.wantPages, tt.wantStart, tt.wantEnd)
			}
		})
	}
}
