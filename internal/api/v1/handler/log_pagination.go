package handler

import "strconv"

const defaultLogBatchSize = 50
const maxLogBatchSize = 100

func parseLogBatchLimit(value string) int {
	if value == "" {
		return defaultLogBatchSize
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > maxLogBatchSize {
		return defaultLogBatchSize
	}
	return limit
}

func parseLogBatchOffset(value string) int {
	offset, err := strconv.Atoi(value)
	if err != nil || offset < 0 {
		return 0
	}
	return offset
}

func trimLogBatch[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) <= limit {
		return rows, false
	}
	return rows[:limit], true
}
