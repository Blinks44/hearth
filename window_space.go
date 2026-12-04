package main

// AppKit NSWindowCollectionBehavior bit flags used on macOS to open a
// previously hidden window on the user's active Space without pulling an
// already-visible window across Spaces.
const (
	nsWindowCollectionBehaviorCanJoinAllSpaces  uintptr = 1 << 0
	nsWindowCollectionBehaviorMoveToActiveSpace uintptr = 1 << 1
)

// applyMoveToActiveSpace returns the updated NSWindow collectionBehavior bitmask
// and whether it changed. AppKit treats CanJoinAllSpaces and MoveToActiveSpace
// as mutually exclusive (combining them raises NSInternalInconsistencyException),
// so MoveToActiveSpace is skipped when CanJoinAllSpaces is already set.
func applyMoveToActiveSpace(behavior uintptr, move bool) (uintptr, bool) {
	if move {
		if behavior&nsWindowCollectionBehaviorCanJoinAllSpaces != 0 {
			return behavior, false
		}
		next := behavior | nsWindowCollectionBehaviorMoveToActiveSpace
		return next, next != behavior
	}
	next := behavior &^ nsWindowCollectionBehaviorMoveToActiveSpace
	return next, next != behavior
}
