package store

import (
	"errors"
	"time"
)

// ValidationError marks an error whose message is safe and meant to be shown to end users
// (bad input). Anything that is not a ValidationError (SQL, driver, network, timeout) must be
// reported generically by callers so raw database errors never reach clients.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(msg string) error { return &ValidationError{Msg: msg} }

// IsValidation reports whether err is (or wraps) a user-facing ValidationError.
func IsValidation(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}

// nonNil guarantees a slice marshals as `[]` instead of `null`; the SPA calls .map/.length on
// these fields unguarded.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// NormalizeComments returns comments with non-nil list and non-nil per-comment tags.
func NormalizeComments(items []CommentV2) []CommentV2 {
	items = nonNil(items)
	for i := range items {
		items[i].Tags = nonNil(items[i].Tags)
	}
	return items
}

// Normalize makes every list field marshal as `[]`. It returns the receiver for chaining.
func (d *TeacherDetailV2) Normalize() *TeacherDetailV2 {
	d.Courses = nonNil(d.Courses)
	d.ScoreDistribution = nonNil(d.ScoreDistribution)
	d.TopTags = nonNil(d.TopTags)
	return d
}

func (d *TeacherDetailV1) Normalize() *TeacherDetailV1 {
	d.Courses = nonNil(d.Courses)
	return d
}

func (p *CommentPage) Normalize() *CommentPage {
	p.Comments = NormalizeComments(p.Comments)
	return p
}

func (d *CourseDetail) Normalize() *CourseDetail {
	d.Rows = nonNil(d.Rows)
	return d
}

func (l *CourseList) Normalize() *CourseList {
	l.Courses = nonNil(l.Courses)
	return l
}

func (r *RecentQueries) Normalize() *RecentQueries {
	r.Teachers = nonNil(r.Teachers)
	r.Courses = nonNil(r.Courses)
	return r
}

func (r *SuggestResult) Normalize() *SuggestResult {
	r.Teachers = nonNil(r.Teachers)
	r.Courses = nonNil(r.Courses)
	r.Colleges = nonNil(r.Colleges)
	return r
}

func (r *DiscoverResult) Normalize() *DiscoverResult {
	r.TopRated = nonNil(r.TopRated)
	r.MostCommented = nonNil(r.MostCommented)
	r.RecentActive = nonNil(r.RecentActive)
	r.HotCourses = nonNil(r.HotCourses)
	r.Colleges = nonNil(r.Colleges)
	return r
}

// NonNilTeacherHits / NonNilCourseHits / NonNilAnnouncements / NonNilCourseRows normalize bare lists.
func NonNilTeacherHits(s []TeacherHit) []TeacherHit            { return nonNil(s) }
func NonNilCourseHits(s []CourseHit) []CourseHit               { return nonNil(s) }
func NonNilAnnouncements(s []Announcement) []Announcement      { return nonNil(s) }
func NonNilCourseRows(s []CourseTeacherRow) []CourseTeacherRow { return nonNil(s) }

// --- V1 Backward-Compatible Types (exact JSON contract of lib/types.ts) ---

type TeacherHit struct {
	TID     string `json:"tid"`
	Name    string `json:"name"`
	College string `json:"college"`
	Score   string `json:"score"`
	// V2 extra fields (omitted in V1 endpoints or harmlessly ignored by V1 clients)
	Title        string   `json:"title,omitempty"`
	NamePinyin   string   `json:"namePinyin,omitempty"`
	RatingCount  int      `json:"ratingCount,omitempty"`
	CommentCount int      `json:"commentCount,omitempty"`
	RollCallRate string   `json:"rollCallRate,omitempty"`
	TopCourses   []string `json:"topCourses,omitempty"`
	Source       string   `json:"source,omitempty"`
}

type CourseGPA struct {
	Name        string   `json:"name"`
	Code        string   `json:"code,omitempty"`
	College     string   `json:"college,omitempty"`
	Credits     *float64 `json:"credits,omitempty"`
	Category    string   `json:"category,omitempty"`
	CertTypes   []string `json:"certTypes,omitempty"`
	RecentTerms []string `json:"recentTerms,omitempty"`
	GPA         string   `json:"gpa"`
	Count       string   `json:"count"`
	GPAMean     *float64 `json:"gpaMean,omitempty"`
	GPAStd      *float64 `json:"gpaStd,omitempty"`
	SampleCount int      `json:"sampleCount,omitempty"`
	Source      string   `json:"source,omitempty"`
}

type TeacherDetailV1 struct {
	TID          string      `json:"tid"`
	Name         string      `json:"name"`
	College      string      `json:"college"`
	Score        string      `json:"score"`
	RatingCount  string      `json:"ratingCount"`
	RollCallRate string      `json:"rollCallRate"`
	CommentCount string      `json:"commentCount"`
	Courses      []CourseGPA `json:"courses"`
}

type CommentV1 struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Likes   int    `json:"likes"`
	Date    string `json:"date"`
}

type GPARowV1 struct {
	Teacher string `json:"teacher"`
	GPA     string `json:"gpa"`
	Count   string `json:"count"`
}

type RecentTeacher struct {
	TID     string `json:"tid,omitempty"`
	Name    string `json:"name"`
	College string `json:"college,omitempty"`
}

type RecentCourse struct {
	Course string `json:"course"`
}

type RecentQueries struct {
	Teachers []RecentTeacher `json:"teachers"`
	Courses  []RecentCourse  `json:"courses"`
}

type CommentPage struct {
	TID      string      `json:"tid"`
	Sort     string      `json:"sort"`
	Total    int         `json:"total"`
	Offset   int         `json:"offset"`
	Limit    int         `json:"limit"`
	Comments []CommentV2 `json:"comments"`
}

type CourseCatalogEntry struct {
	Term            string   `json:"term"`
	TermLabel       string   `json:"termLabel"`
	Code            string   `json:"code"`
	OldCode         string   `json:"oldCode,omitempty"`
	DisplayCode     string   `json:"displayCode,omitempty"`
	Name            string   `json:"name"`
	Credits         *float64 `json:"credits,omitempty"`
	WeeklyHours     string   `json:"weeklyHours,omitempty"`
	College         string   `json:"college,omitempty"`
	Category        string   `json:"category,omitempty"`
	GeneralGroup    string   `json:"generalGroup,omitempty"`
	GeneralBadge    string   `json:"generalBadge,omitempty"`
	CertTypes       []string `json:"certTypes,omitempty"`
	ProgramTags     []string `json:"programTags,omitempty"`
	HasPrerequisite bool     `json:"hasPrerequisite,omitempty"`
	SubTerm         string   `json:"subTerm,omitempty"`
}

type SectionTermOption struct {
	Term      string `json:"term"`
	TermLabel string `json:"termLabel"`
	Count     int    `json:"count"`
}

type CourseSection struct {
	Xkkh         string   `json:"xkkh"`
	Term         string   `json:"term"`
	TermLabel    string   `json:"termLabel"`
	SubTerm      string   `json:"subTerm,omitempty"`
	CourseCode   string   `json:"courseCode,omitempty"`
	CourseName   string   `json:"courseName,omitempty"`
	TeacherNames []string `json:"teacherNames"`
	TeacherTIDs  []string `json:"teacherTids,omitempty"`
	College      string   `json:"college,omitempty"`
	Credits      *float64 `json:"credits,omitempty"`
	WeeklyHours  string   `json:"weeklyHours,omitempty"`
	Schedule     string   `json:"schedule,omitempty"`
	Location     string   `json:"location,omitempty"`
	Campus       string   `json:"campus,omitempty"`
	ExamTime     string   `json:"examTime,omitempty"`
	MidtermTime  string   `json:"midtermTime,omitempty"`
	Enrolled     int      `json:"enrolled,omitempty"`
	MajorTarget  string   `json:"majorTarget,omitempty"`
}

type SectionsPage struct {
	Term     string              `json:"term"`
	Terms    []SectionTermOption `json:"terms"`
	Total    int                 `json:"total"`
	Sections []CourseSection     `json:"sections"`
}

type CourseDetail struct {
	Course           string               `json:"course"`
	EnglishName      string               `json:"englishName,omitempty"`
	Code             string               `json:"code,omitempty"`
	OldCode          string               `json:"oldCode,omitempty"`
	Codes            []string             `json:"codes,omitempty"`
	College          string               `json:"college,omitempty"`
	Credits          *float64             `json:"credits,omitempty"`
	WeeklyHours      string               `json:"weeklyHours,omitempty"`
	TotalHours       string               `json:"totalHours,omitempty"`
	CourseType       string               `json:"courseType,omitempty"`
	Category         string               `json:"category,omitempty"`
	GeneralGroup     string               `json:"generalGroup,omitempty"`
	GeneralBadge     string               `json:"generalBadge,omitempty"`
	CertTypes        []string             `json:"certTypes,omitempty"`
	ProgramTags      []string             `json:"programTags,omitempty"`
	HasPrerequisite  *bool                `json:"hasPrerequisite,omitempty"`
	Prerequisites    string               `json:"prerequisites,omitempty"`
	AllowExempt      string               `json:"allowExempt,omitempty"`
	AllowMakeup      string               `json:"allowMakeup,omitempty"`
	RecommendedGrade string               `json:"recommendedGrade,omitempty"`
	Textbooks        string               `json:"textbooks,omitempty"`
	Status           string               `json:"status,omitempty"`
	TermsOffered     []string             `json:"termsOffered,omitempty"`
	FirstTerm        string               `json:"firstTerm,omitempty"`
	LatestTerm       string               `json:"latestTerm,omitempty"`
	SubTerm          string               `json:"subTerm,omitempty"`
	Offerings        []CourseCatalogEntry `json:"offerings,omitempty"`
	SectionTerms     []SectionTermOption  `json:"sectionTerms,omitempty"`
	TotalSections    int                  `json:"totalSections,omitempty"`
	Sections         []CourseSection      `json:"sections,omitempty"`
	Variants         []string             `json:"variants,omitempty"`
	Rows             []CourseTeacherRow   `json:"rows"`
}

type CourseList struct {
	Query   string      `json:"query"`
	Courses []CourseHit `json:"courses"`
}

// --- V2 Rich Types ---

type ScoreBucket struct {
	Score int `json:"score"`
	Count int `json:"count"`
}

type ViewerRating struct {
	Score    *int `json:"score"`
	RollCall int  `json:"rollCall"` // -1 no, 0 unset, 1 yes
}

type TeacherBreakdown struct {
	UpstreamScore        *float64 `json:"upstreamScore"`
	UpstreamRatingCount  int      `json:"upstreamRatingCount"`
	UpstreamRollCallRate *float64 `json:"upstreamRollCallRate"`
	UpstreamCommentCount int      `json:"upstreamCommentCount"`
	LocalScore           *float64 `json:"localScore"`
	LocalRatingCount     int      `json:"localRatingCount"`
	LocalRollCallYes     int      `json:"localRollCallYes"`
	LocalRollCallNo      int      `json:"localRollCallNo"`
	LocalCommentCount    int      `json:"localCommentCount"`
}

type TeacherProfileUpdate struct {
	College       *string `json:"college"`
	Title         *string `json:"title"`
	Department    *string `json:"department"`
	Email         *string `json:"email"`
	Office        *string `json:"office"`
	ResearchAreas *string `json:"researchAreas"`
	Bio           *string `json:"bio"`
}

type CreateTeacherInput struct {
	Name          string   `json:"name"`
	College       string   `json:"college"`
	Title         string   `json:"title"`
	Department    string   `json:"department"`
	Email         string   `json:"email"`
	Office        string   `json:"office"`
	ResearchAreas string   `json:"researchAreas"`
	Bio           string   `json:"bio"`
	CourseName    string   `json:"courseName"`
	Courses       []string `json:"courses"`
}

type TeacherDetailV2 struct {
	TID               string              `json:"tid"`
	Name              string              `json:"name"`
	NamePinyin        string              `json:"namePinyin"`
	College           string              `json:"college"`
	Title             string              `json:"title"`
	Department        string              `json:"department"`
	Email             string              `json:"email"`
	Office            string              `json:"office"`
	ResearchAreas     string              `json:"researchAreas"`
	Bio               string              `json:"bio"`
	Source            string              `json:"source"`
	Score             string              `json:"score"`
	ScoreNum          *float64            `json:"scoreNum"`
	RatingCount       int                 `json:"ratingCount"`
	RollCallRate      string              `json:"rollCallRate"`
	RollCallRateNum   *float64            `json:"rollCallRateNum"`
	CommentCount      int                 `json:"commentCount"`
	ViewCount         int64               `json:"viewCount"`
	LastSyncedAt      *time.Time          `json:"lastSyncedAt"`
	DetailSynced      bool                `json:"detailSynced"`
	CommentsSynced    bool                `json:"commentsSynced"`
	Courses           []CourseGPA         `json:"courses"`
	SectionTerms      []SectionTermOption `json:"sectionTerms,omitempty"`
	TotalSections     int                 `json:"totalSections,omitempty"`
	Sections          []CourseSection     `json:"sections,omitempty"`
	Breakdown         TeacherBreakdown    `json:"breakdown"`
	ScoreDistribution []ScoreBucket       `json:"scoreDistribution"`
	TopTags           []TagCount          `json:"topTags"`
	ViewerRating      *ViewerRating       `json:"viewerRating,omitempty"`
}

type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type CommentV2 struct {
	ID         int64    `json:"id"`
	TID        string   `json:"tid"`
	Source     string   `json:"source"`
	CourseName string   `json:"courseName,omitempty"`
	Content    string   `json:"content"`
	Tags       []string `json:"tags"`
	Likes      int      `json:"likes"`
	Dislikes   int      `json:"dislikes"`
	NetVotes   int      `json:"netVotes"`
	Date       string   `json:"date"`
	ViewerVote int      `json:"viewerVote"` // -1, 0, 1
}

type CourseHit struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	EnglishName     string   `json:"englishName,omitempty"`
	Code            string   `json:"code,omitempty"`
	OldCode         string   `json:"oldCode,omitempty"`
	Codes           []string `json:"codes,omitempty"`
	College         string   `json:"college,omitempty"`
	Credits         *float64 `json:"credits,omitempty"`
	WeeklyHours     string   `json:"weeklyHours,omitempty"`
	Category        string   `json:"category,omitempty"`
	GeneralGroup    string   `json:"generalGroup,omitempty"`
	GeneralBadge    string   `json:"generalBadge,omitempty"`
	CertTypes       []string `json:"certTypes,omitempty"`
	ProgramTags     []string `json:"programTags,omitempty"`
	HasPrerequisite *bool    `json:"hasPrerequisite,omitempty"`
	Status          string   `json:"status,omitempty"`
	LatestTerm      string   `json:"latestTerm,omitempty"`
	SubTerm         string   `json:"subTerm,omitempty"`
	TeacherCount    int      `json:"teacherCount"`
	GPATeacherCount int      `json:"gpaTeacherCount,omitempty"`
	VariantCount    int      `json:"variantCount,omitempty"`
	AvgGPA          *float64 `json:"avgGpa,omitempty"`
	Source          string   `json:"source"`
}

type CourseSearchFilter struct {
	Query        string
	College      string
	Category     string
	GeneralGroup string
	GeneralBadge string
	Cert         string
	Tag          string
	HasGPA       bool
	Limit        int
	Offset       int
}

type CourseTeacherRow struct {
	TeacherName  string   `json:"teacher"`
	TID          string   `json:"tid,omitempty"`
	College      string   `json:"college,omitempty"`
	Score        string   `json:"score"`
	ScoreNum     *float64 `json:"scoreNum,omitempty"`
	RollCallRate string   `json:"rollCallRate"`
	CommentCount int      `json:"commentCount"`
	GPA          string   `json:"gpa"`
	GPAMean      *float64 `json:"gpaMean,omitempty"`
	GPAStd       *float64 `json:"gpaStd,omitempty"`
	Count        string   `json:"count"`
	SampleCount  int      `json:"sampleCount"`
	RecentTerms  []string `json:"recentTerms,omitempty"`
	Variant      string   `json:"variant,omitempty"`
	Source       string   `json:"source"`
}

type CollegeStat struct {
	Name         string `json:"name"`
	TeacherCount int    `json:"teacherCount"`
}

type SiteStats struct {
	Teachers int64 `json:"teachers"`
	Courses  int64 `json:"courses"`
	Comments int64 `json:"comments"`
	Ratings  int64 `json:"ratings"`
	Visits   int64 `json:"visits"`
	Queries  int64 `json:"queries"`
}

type Announcement struct {
	ID        int64     `json:"id"`
	Level     string    `json:"level"` // info | update | notice
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	LinkURL   string    `json:"linkUrl,omitempty"`
	Pinned    bool      `json:"pinned"`
	CreatedAt time.Time `json:"createdAt"`
}

type SuggestResult struct {
	Teachers []TeacherHit `json:"teachers"`
	Courses  []CourseHit  `json:"courses"`
	Colleges []string     `json:"colleges"`
}

type DiscoverResult struct {
	TopRated      []TeacherHit  `json:"topRated"`
	MostCommented []TeacherHit  `json:"mostCommented"`
	RecentActive  []TeacherHit  `json:"recentActive"`
	HotCourses    []CourseHit   `json:"hotCourses"`
	Colleges      []CollegeStat `json:"colleges"`
	Stats         SiteStats     `json:"stats"`
}

type CommentFilter struct {
	TID        int64
	Sort       string // time | rate
	Source     string // all | local | upstream
	CourseName string
	Query      string
	Tag        string
	Limit      int
	Offset     int
	ViewerHash string
}

type SearchFilter struct {
	Query    string
	College  string
	Sort     string // relevance | score_desc | score_asc | comments_desc | ratings_desc
	MinScore float64
	Limit    int
	Offset   int
}
