package migrations

import _ "embed"

//go:embed 001_init.sql
var InitSQL string

//go:embed 002_perf_indexes.sql
var PerfIndexesSQL string

//go:embed 003_search_and_gpa.sql
var SearchAndGPASQL string

//go:embed 004_course_catalog.sql
var CourseCatalogSQL string

//go:embed 005_full_catalog_and_sections.sql
var FullCatalogAndSectionsSQL string

// All returns the migrations in the order they must be applied. Every file is idempotent and is
// re-applied on each start.
func All() []string {
	return []string{InitSQL, PerfIndexesSQL, SearchAndGPASQL, CourseCatalogSQL, FullCatalogAndSectionsSQL}
}
