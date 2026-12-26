package api

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"chalaoshi-backend/internal/cache"
	"chalaoshi-backend/internal/normalize"
	"chalaoshi-backend/internal/store"
)

func (s *Server) siteOrigin(r *http.Request) string {
	if s.cfg.SiteURL != "" {
		return s.cfg.SiteURL
	}
	scheme := "http"
	if r.TLS != nil || (s.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nSitemap: %s/sitemap.xml\n", s.siteOrigin(r))
}

func coursePath(name string) string {
	return "/course/" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	origin := s.siteOrigin(r)
	build := func(ctx context.Context) (string, error) {
		// The DB listing (a scan of every teacher and course) is cached independently of the
		// origin, so a spoofed Host header cannot multiply cache entries or DB scans.
		entries, err := cache.GetOrLoad(ctx, s.cache, "sitemap:entries", 15*time.Minute, 0, s.db.SitemapEntries)
		if err != nil {
			return "", err
		}
		var document strings.Builder
		document.Grow(len(entries)*(len(origin)+48) + 512)
		document.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		appendURL := func(path string) {
			document.WriteString("<url><loc>")
			xml.EscapeText(&document, []byte(origin+path))
			document.WriteString("</loc></url>\n")
		}
		appendURL("/")
		appendURL("/course")
		appendURL("/docs")
		for _, entry := range entries {
			if entry.Kind == "teacher" {
				appendURL("/teacher/" + entry.Value)
			} else {
				appendURL(coursePath(entry.Value))
			}
		}
		document.WriteString("</urlset>")
		return document.String(), nil
	}
	var document string
	var err error
	if s.cfg.SiteURL == "" {
		document, err = build(r.Context())
	} else {
		document, err = cache.GetOrLoad(r.Context(), s.cache, "sitemap:"+origin, 15*time.Minute, 0, build)
	}
	if err != nil {
		http.Error(w, "站点地图暂时不可用", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=900")
	fmt.Fprint(w, document)
}

type pageInfo struct {
	Title, Description, Canonical, Origin, Robots string
	Schema                                        map[string]string
	Links                                         []pageLink
}

type pageLink struct {
	Path, Text string
}

// bootDiscoverPayload is seeded straight into the SPA's ['discover'] query, so every list the SPA
// maps over (including colleges for the directory tab & filter dropdown) is always present.
type bootDiscoverPayload struct {
	TopRated      []store.TeacherHit  `json:"topRated"`
	MostCommented []store.TeacherHit  `json:"mostCommented"`
	HotCourses    []store.CourseHit   `json:"hotCourses"`
	Colleges      []store.CollegeStat `json:"colleges"`
	Stats         store.SiteStats     `json:"stats"`
}

type clientBoot struct {
	Discover   *bootDiscoverPayload   `json:"discover,omitempty"`
	Recent     *store.RecentQueries   `json:"recent,omitempty"`
	Teacher    *store.TeacherDetailV2 `json:"teacher,omitempty"`
	Comments   *store.CommentPage     `json:"comments,omitempty"`
	Course     *store.CourseDetail    `json:"course,omitempty"`
	CourseList *store.CourseList      `json:"courseList,omitempty"`
	ServedAt   int64                  `json:"servedAt"`
}

func (s *Server) bootDiscover(ctx context.Context) *bootDiscoverPayload {
	res, err := cache.GetOrLoad(ctx, s.cache, "discover", 30*time.Second, 3*time.Minute, func(ctx context.Context) (store.DiscoverResult, error) {
		v, err := s.db.GetDiscover(ctx)
		if err != nil {
			return store.DiscoverResult{}, err
		}
		return *v, nil
	})
	if err != nil {
		return nil
	}
	res.Normalize()
	return &bootDiscoverPayload{
		TopRated:      res.TopRated,
		MostCommented: res.MostCommented,
		HotCourses:    res.HotCourses,
		Colleges:      res.Colleges,
		Stats:         res.Stats,
	}
}

func (s *Server) bootRecent(ctx context.Context) *store.RecentQueries {
	res, err := cache.GetOrLoad(ctx, s.cache, "recent", 15*time.Second, 60*time.Second, func(ctx context.Context) (store.RecentQueries, error) {
		return s.db.GetRecentQueries(ctx), nil
	})
	if err != nil {
		return nil
	}
	if len(res.Teachers) > 8 {
		res.Teachers = res.Teachers[:8]
	}
	if len(res.Courses) > 8 {
		res.Courses = res.Courses[:8]
	}
	return res.Normalize()
}

func (s *Server) bootTeacher(ctx context.Context, tid int64) *store.TeacherDetailV2 {
	key := fmt.Sprintf("teacher:%d:boot", tid)
	detail, err := cache.GetOrLoad(ctx, s.cache, key, 15*time.Second, 0, func(ctx context.Context) (store.TeacherDetailV2, error) {
		v, err := s.db.GetTeacherDetail(ctx, tid, "")
		if err != nil {
			return store.TeacherDetailV2{}, err
		}
		return *v, nil
	})
	if err != nil {
		return nil
	}
	return detail.Normalize()
}

func (s *Server) bootComments(ctx context.Context, tid int64) *store.CommentPage {
	key := fmt.Sprintf("comments:%d:boot", tid)
	page, err := cache.GetOrLoad(ctx, s.cache, key, 10*time.Second, 0, func(ctx context.Context) (store.CommentPage, error) {
		items, total, err := s.db.GetComments(ctx, store.CommentFilter{
			TID:    tid,
			Sort:   "time",
			Limit:  20,
			Offset: 0,
		})
		if err != nil {
			return store.CommentPage{}, err
		}
		return store.CommentPage{
			TID:      strconv.FormatInt(tid, 10),
			Sort:     "time",
			Total:    total,
			Offset:   0,
			Limit:    20,
			Comments: items,
		}, nil
	})
	if err != nil {
		return nil
	}
	return page.Normalize()
}

func (s *Server) bootCourse(ctx context.Context, course string) *store.CourseDetail {
	ck := normalize.CourseCanonicalKey(course)
	if ck == "" {
		ck = course
	}
	key := "course:" + ck + ":boot"
	detail, err := cache.GetOrLoad(ctx, s.cache, key, 15*time.Second, 0, func(ctx context.Context) (store.CourseDetail, error) {
		d, _, err := s.db.GetCourseDetail(ctx, course)
		return d, err
	})
	if err != nil || (len(detail.Rows) == 0 && detail.Code == "" && len(detail.Offerings) == 0 && detail.TotalSections == 0) {
		return nil
	}
	return detail.Normalize()
}

func (s *Server) bootCourseList(ctx context.Context) *store.CourseList {
	if s.search != nil && s.search.Ready() {
		if courses, ok := s.search.SearchCourses("", 36); ok {
			return (&store.CourseList{Query: "", Courses: courses}).Normalize()
		}
	}
	key := "page:courses:list:36"
	list, err := cache.GetOrLoad(ctx, s.cache, key, 30*time.Second, 0, func(ctx context.Context) (store.CourseList, error) {
		courses, err := s.db.SearchCourses(ctx, "", 36)
		if err != nil {
			return store.CourseList{}, err
		}
		return store.CourseList{Query: "", Courses: courses}, nil
	})
	if err != nil {
		return nil
	}
	return list.Normalize()
}

// bootBudget bounds how long the HTML response may wait on boot data. Boot is only a head start for
// the SPA (which fetches whatever is missing itself), so a slow database must never delay the page:
// parts that are not ready within the budget are simply omitted.
const bootBudget = 350 * time.Millisecond

// bootForRequest assembles the JSON boot payload. tid (when > 0) is the already-canonical teacher
// id resolved by servePage, so aliases are not looked up a second time.
func (s *Server) bootForRequest(ctx context.Context, r *http.Request, status int, tid int64) *clientBoot {
	if status != http.StatusOK || r.URL.Path == "/_ops" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, bootBudget)
	defer cancel()

	boot := &clientBoot{ServedAt: time.Now().UnixMilli()}
	var wg sync.WaitGroup
	// Each task writes a distinct field, so tasks can run concurrently without locking.
	run := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }() // boot is best effort; never take the page down
			fn()
		}()
	}
	switch {
	case r.URL.Path == "/":
		run(func() { boot.Discover = s.bootDiscover(ctx) })
		run(func() { boot.Recent = s.bootRecent(ctx) })
	case r.URL.Path == "/course":
		run(func() { boot.Recent = s.bootRecent(ctx) })
		run(func() { boot.CourseList = s.bootCourseList(ctx) })
	case strings.HasPrefix(r.URL.Path, "/course/"):
		if course := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/course/")); course != "" {
			run(func() { boot.Course = s.bootCourse(ctx, course) })
		}
		run(func() { boot.Recent = s.bootRecent(ctx) })
	case strings.HasPrefix(r.URL.Path, "/teacher/") && tid > 0:
		run(func() { boot.Teacher = s.bootTeacher(ctx, tid) })
		run(func() { boot.Comments = s.bootComments(ctx, tid) })
	}
	wg.Wait()
	if boot.Teacher == nil {
		boot.Comments = nil // comments without their teacher are useless (and tid may not exist)
	}
	if boot.Discover == nil && boot.Recent == nil && boot.Teacher == nil && boot.Comments == nil && boot.Course == nil && boot.CourseList == nil {
		return nil
	}
	return boot
}

// summaryBudget bounds the DB lookup that feeds a teacher/course page head.
const summaryBudget = time.Second

const (
	defaultTitle       = "查老师 Pro · 浙江大学匿名教评与选课绩点平台"
	defaultDescription = "查询浙江大学教师评价、授课课程、点名情况和历史绩点，按姓名、拼音或学院查找老师，参考同学的匿名选课体验。"
)

// genericPageInfo is the head served when page data could not be loaded: not indexable, no
// canonical/OG block, but a sane title so the tab and shared links still look right.
func genericPageInfo(origin string) pageInfo {
	return pageInfo{Title: defaultTitle, Description: defaultDescription, Origin: origin, Robots: "noindex, follow"}
}

func (s *Server) page(r *http.Request) (pageInfo, int) {
	path := r.URL.Path
	info := pageInfo{Origin: s.siteOrigin(r), Robots: "index, follow"}
	info.Canonical = info.Origin + path
	query := r.URL.Query()
	kind := "WebPage"
	switch {
	case path == "/":
		kind = "WebSite"
		info.Title = defaultTitle
		info.Description = defaultDescription
		if query.Has("q") || query.Has("college") || query.Has("sort") || query.Has("minScore") {
			info.Robots = "noindex, follow"
		}
	case path == "/course":
		info.Title = "浙江大学课程绩点查询 · 查老师 Pro"
		info.Description = "按课程查询浙大不同任课教师的历史平均绩点、标准差和样本量，结合匿名评价辅助选课。"
	case path == "/docs":
		info.Title = "浙江大学教评与绩点查询 API 文档 · 查老师 Pro"
		info.Description = "查老师 Pro 开放 API 文档，包含教师检索、评价、课程绩点等查询示例和选课规划 Agent Skill。"
	case path == "/_ops":
		return pageInfo{Title: "运营管理台 · 查老师 Pro", Robots: "noindex, nofollow, nosnippet"}, 200
	case strings.HasPrefix(path, "/teacher/"), strings.HasPrefix(path, "/course/"):
		var tid int64
		var course string
		var key string
		if strings.HasPrefix(path, "/teacher/") {
			var err error
			tid, err = parseTID(strings.TrimPrefix(path, "/teacher/"))
			if err != nil {
				return pageInfo{}, 404
			}
			id := strconv.FormatInt(tid, 10)
			info.Canonical = info.Origin + "/teacher/" + id
			key = "teacher:" + id + ":summary"
		} else {
			course = strings.TrimSpace(strings.TrimPrefix(path, "/course/"))
			if course == "" || !utf8.ValidString(course) || utf8.RuneCountInString(course) > 80 || strings.Contains(strings.TrimPrefix(r.URL.EscapedPath(), "/course/"), "/") {
				return pageInfo{}, 404
			}
			ck := normalize.CourseCanonicalKey(course)
			if ck == "" {
				ck = course
			}
			info.Canonical = info.Origin + coursePath(normalize.CourseDisplayName(course))
			key = "course:" + ck + ":summary"
		}
		// The head is a nicety, not a prerequisite: give the lookup a short budget and fall back to a
		// generic head when the database is slow or down so the SPA (which fetches its own data and
		// shows its own error state) still loads. The load keeps running detached and warms the cache.
		sctx, cancel := context.WithTimeout(r.Context(), summaryBudget)
		defer cancel()
		summary, err := cache.GetOrLoad(sctx, s.cache, key, 5*time.Minute, 0, func(ctx context.Context) (store.PageSummary, error) {
			return s.db.PageSummary(ctx, tid, course)
		})
		if errors.Is(err, store.ErrNotFound) {
			return pageInfo{}, 404
		}
		if err != nil {
			return genericPageInfo(info.Origin), 200
		}
		if tid > 0 {
			info.Title = summary.Name + " 教师评价与课程绩点 · 浙江大学 · 查老师 Pro"
			info.Description = fmt.Sprintf("查看浙江大学%s%s老师的 %d 条匿名评价、教学评分、点名情况和所授课程历史绩点。", summary.College, summary.Name, summary.Comments)
			for _, name := range summary.Related {
				info.Links = append(info.Links, pageLink{coursePath(name), name})
			}
		} else {
			info.Title = summary.Name + " 课程绩点与任课教师 · 浙江大学 · 查老师 Pro"
			var metaParts []string
			if summary.Code != "" {
				metaParts = append(metaParts, "课程代码 "+summary.Code)
			}
			if summary.College != "" {
				metaParts = append(metaParts, summary.College)
			}
			if summary.Credits != nil {
				metaParts = append(metaParts, fmt.Sprintf("%.1f 学分", *summary.Credits))
			}
			if len(metaParts) > 0 {
				info.Description = "查看浙江大学《" + summary.Name + "》（" + strings.Join(metaParts, " · ") + "）不同任课教师的历史平均绩点、标准差、样本量与匿名教评。"
			} else {
				info.Description = "查看浙江大学《" + summary.Name + "》不同任课教师的历史平均绩点、标准差、样本量与匿名教评。"
			}
		}
		if len(summary.Related) > 0 {
			label := "部分任课教师"
			if tid > 0 {
				label = "相关课程"
			}
			info.Description += label + "包括" + strings.Join(summary.Related[:min(3, len(summary.Related))], "、") + "。"
		}
	default:
		return pageInfo{}, 404
	}
	info.Schema = map[string]string{
		"@context": "https://schema.org", "@type": kind, "url": info.Canonical,
		"name": info.Title, "description": info.Description, "inLanguage": "zh-CN",
	}
	if kind == "WebSite" {
		info.Schema["name"] = "查老师 Pro"
	}
	return info, 200
}

var pageHead = template.Must(template.New("head").Parse(`<title>{{.Title}}</title>
<meta name="description" content="{{.Description}}">
<meta name="robots" content="{{.Robots}}">
{{if .Canonical}}<link rel="canonical" href="{{.Canonical}}">
<meta property="og:type" content="website">
<meta property="og:site_name" content="查老师 Pro">
<meta property="og:locale" content="zh_CN">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.Canonical}}">
<meta property="og:image" content="{{.Origin}}/icon.png">
<meta name="twitter:card" content="summary">
<script type="application/ld+json">{{.Schema}}</script>{{end}}`))

var pageBody = template.Must(template.New("body").Parse(`<main class="container ssr-fallback"><h1>{{.Title}}</h1><p>{{.Description}}</p>
<nav><a href="/">查老师</a> · <a href="/course">查绩点</a> · <a href="/docs">开放 API</a></nav>
{{range .Links}}<a href="{{.Path}}">{{.Text}}</a> {{end}}</main>`))

func (s *Server) servePage(w http.ResponseWriter, r *http.Request, index *indexFile) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/course" {
		if name := strings.TrimSpace(r.URL.Query().Get("course")); name != "" && name != "." && name != ".." {
			http.Redirect(w, r, coursePath(name), http.StatusMovedPermanently)
			return
		}
	}
	// Resolved once here (in-memory alias map); a non-canonical tid is redirected, so past this
	// point tid is canonical and is reused for the boot payload.
	var teacherTID int64
	if strings.HasPrefix(r.URL.Path, "/teacher/") {
		if tid, err := parseTID(strings.TrimPrefix(r.URL.Path, "/teacher/")); err == nil {
			canonical := s.db.ResolveTeacherTID(r.Context(), tid)
			if canonical != tid {
				http.Redirect(w, r, "/teacher/"+strconv.FormatInt(canonical, 10), http.StatusMovedPermanently)
				return
			}
			teacherTID = tid
		}
	}
	html, err := index.get()
	if err != nil {
		http.Error(w, "页面暂时不可用", 503)
		return
	}
	info, status := s.page(r)
	if status == 404 {
		info = pageInfo{Title: "页面未找到 · 查老师 Pro", Robots: "noindex, follow"}
	}
	if strings.HasPrefix(info.Robots, "noindex") {
		w.Header().Set("X-Robots-Tag", info.Robots)
	}
	if r.Method == http.MethodGet && status == http.StatusOK && r.URL.Path != "/_ops" {
		s.recordEvent(r, "visit", r.URL.Path, r.URL.Path)
	}
	var head, body bytes.Buffer
	if err := pageHead.Execute(&head, info); err != nil {
		http.Error(w, "页面暂时不可用", 500)
		return
	}
	if err := pageBody.Execute(&body, info); err != nil {
		http.Error(w, "页面暂时不可用", 500)
		return
	}
	html = bytes.Replace(html, []byte(`<meta name="page-head" />`), head.Bytes(), 1)
	html = bytes.Replace(html, []byte(`<div id="root">`), append([]byte(`<div id="root">`), body.Bytes()...), 1)
	if boot := s.bootForRequest(r.Context(), r, status, teacherTID); boot != nil {
		if raw, mErr := json.Marshal(boot); mErr == nil {
			script := append([]byte(`<script id="chalaoshi-boot" type="application/json">`), raw...)
			script = append(script, []byte(`</script>`)...)
			html = bytes.Replace(html, []byte(`<!--chalaoshi-boot-->`), script, 1)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(html)
}
