package main

import "testing"

func TestApplyMoveToActiveSpace(t *testing.T) {
	const fullScreenPrimary uintptr = 1 << 7

	cases := []struct {
		name        string
		behavior    uintptr
		move        bool
		want        uintptr
		wantChanged bool
	}{
		{
			name:        "enable preserves existing flags",
			behavior:    fullScreenPrimary,
			move:        true,
			want:        fullScreenPrimary | nsWindowCollectionBehaviorMoveToActiveSpace,
			wantChanged: true,
		},
		{
			name:        "enable is idempotent",
			behavior:    fullScreenPrimary | nsWindowCollectionBehaviorMoveToActiveSpace,
			move:        true,
			want:        fullScreenPrimary | nsWindowCollectionBehaviorMoveToActiveSpace,
			wantChanged: false,
		},
		{
			name:        "enable skips when CanJoinAllSpaces is set",
			behavior:    nsWindowCollectionBehaviorCanJoinAllSpaces | fullScreenPrimary,
			move:        true,
			want:        nsWindowCollectionBehaviorCanJoinAllSpaces | fullScreenPrimary,
			wantChanged: false,
		},
		{
			name:        "disable clears only MoveToActiveSpace",
			behavior:    fullScreenPrimary | nsWindowCollectionBehaviorMoveToActiveSpace,
			move:        false,
			want:        fullScreenPrimary,
			wantChanged: true,
		},
		{
			name:        "disable is idempotent",
			behavior:    fullScreenPrimary,
			move:        false,
			want:        fullScreenPrimary,
			wantChanged: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := applyMoveToActiveSpace(tc.behavior, tc.move)
			if got != tc.want || changed != tc.wantChanged {
				t.Fatalf("applyMoveToActiveSpace(%#x, %v) = (%#x, %v), want (%#x, %v)",
					tc.behavior, tc.move, got, changed, tc.want, tc.wantChanged)
			}
		})
	}
}
