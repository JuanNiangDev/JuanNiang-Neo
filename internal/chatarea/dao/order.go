package dao

import (
	"cmp"
	"maps"
	"slices"

	"JuanNiang-Neo/internal/chatarea/modules"
)

func sortedKeys[V any](items map[string]V) []string {
	return slices.Sorted(maps.Keys(items))
}

func values[K comparable, V any](items map[K]V) []V {
	return slices.Collect(maps.Values(items))
}

func compareDay(aArea, aDate, bArea, bDate string) int {
	if byArea := cmp.Compare(aArea, bArea); byArea != 0 {
		return byArea
	}
	return cmp.Compare(aDate, bDate)
}

func sortDays(rows []modules.Day) {
	slices.SortFunc(rows, func(a, b modules.Day) int { return compareDay(a.ChatAreaID, a.Date, b.ChatAreaID, b.Date) })
}

func sortMembers(rows []modules.MemberDay) {
	slices.SortFunc(rows, func(a, b modules.MemberDay) int {
		if byDay := compareDay(a.ChatAreaID, a.Date, b.ChatAreaID, b.Date); byDay != 0 {
			return byDay
		}
		return cmp.Compare(a.UserID, b.UserID)
	})
}

func sortWords(rows []modules.WordDay) {
	slices.SortFunc(rows, func(a, b modules.WordDay) int {
		if byDay := compareDay(a.ChatAreaID, a.Date, b.ChatAreaID, b.Date); byDay != 0 {
			return byDay
		}
		return cmp.Compare(a.Word, b.Word)
	})
}
