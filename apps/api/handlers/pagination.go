package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
)

func parsePaginationParams(c *fiber.Ctx, defaultSize, maxSize int) (page int, pageSize int, offset int, explicit bool) {
	rawPage := c.Query("page")
	rawSize := c.Query("page_size")
	if rawSize == "" {
		rawSize = c.Query("limit")
	}
	explicit = rawPage != "" || rawSize != "" || c.Query("paginated") == "true"

	page = 1
	if p, err := strconv.Atoi(rawPage); err == nil && p >= 1 {
		page = p
	}

	pageSize = defaultSize
	if s, err := strconv.Atoi(rawSize); err == nil && s >= 1 {
		pageSize = s
	}
	if maxSize > 0 && pageSize > maxSize {
		pageSize = maxSize
	}
	offset = (page - 1) * pageSize
	return page, pageSize, offset, explicit
}

func totalPagesForCount(total int64, pageSize int) int {
	if total <= 0 || pageSize <= 0 {
		return 1
	}
	pages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if pages < 1 {
		return 1
	}
	return pages
}
