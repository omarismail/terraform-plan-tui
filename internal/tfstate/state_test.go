package tfstate

import "testing"

func TestNavigationHelpers(t *testing.T) {
	s := loadState(t, "state.json")

	t.Run("At bounds", func(t *testing.T) {
		tests := []struct {
			name     string
			col, row int
			want     string // "" = nil expected
		}{
			{"first cell", 0, 0, "aws_s3_bucket.assets"},
			{"last column", 3, 0, "aws_db_instance.db"},
			{"negative col", -1, 0, ""},
			{"negative row", 0, -1, ""},
			{"col past end", 4, 0, ""},
			{"row past end", 0, 3, ""},
		}
		for _, tt := range tests {
			n := s.At(tt.col, tt.row)
			switch {
			case tt.want == "" && n != nil:
				t.Errorf("%s: At(%d,%d) = %s, want nil", tt.name, tt.col, tt.row, n.Addr)
			case tt.want != "" && (n == nil || n.Addr != tt.want):
				t.Errorf("%s: At(%d,%d) = %v, want %s", tt.name, tt.col, tt.row, n, tt.want)
			}
		}
	})

	t.Run("ColLen", func(t *testing.T) {
		tests := []struct {
			col, want int
		}{
			{0, 3}, {1, 1}, {2, 1}, {3, 1}, {-1, 0}, {4, 0},
		}
		for _, tt := range tests {
			if got := s.ColLen(tt.col); got != tt.want {
				t.Errorf("ColLen(%d) = %d, want %d", tt.col, got, tt.want)
			}
		}
	})

	t.Run("Locate", func(t *testing.T) {
		col, row, ok := s.Locate("aws_instance.web")
		if !ok || col != 2 || row != 0 {
			t.Errorf("Locate(aws_instance.web) = (%d,%d,%v), want (2,0,true)", col, row, ok)
		}
		// Locate is by block address; instance addresses do not resolve.
		if _, _, ok := s.Locate("aws_instance.web[0]"); ok {
			t.Error("Locate(aws_instance.web[0]) ok = true, want false")
		}
		if _, _, ok := s.Locate("nope.nothing"); ok {
			t.Error("Locate(nope.nothing) ok = true, want false")
		}
	})
}
