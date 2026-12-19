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
	"os"
	"strconv"
	"strings"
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
		entries, err := s.db.SitemapEntries(ctx)
		if err != nil {
			return "", err
		}
		var document strings.Builder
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

type bootDiscoverPayload struct {
	TopRated      []store.TeacherHit  `json:"topRated,omitempty"`
	MostCommented []store.TeacherHit  `json:"mostCommented,omitempty"`
	HotCourses    []store.CourseHit   `json:"hotCourses,omitempty"`
	Colleges      []store.CollegeStat `json:"colleges,omitempty"`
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

func (s *Server) bootDiscover(ctx context.Context, includeColleges bool) *bootDiscoverPayload {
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
	payload := &bootDiscoverPayload{
		TopRated:      res.TopRated,
		MostCommented: res.MostCommented,
		HotCourses:    res.HotCourses,
		Stats:         res.Stats,
	}
	if includeColleges {
		payload.Colleges = res.Colleges
	}
	return payload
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
	return &res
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
	return &detail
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
	return &page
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
	if err != nil || len(detail.Rows) == 0 {
		return nil
	}
	return &detail
}

func (s *Server) bootCourseList(ctx context.Context) *store.CourseList {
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
	return &list
}

func (s *Server) bootForRequest(ctx context.Context, r *http.Request, status int) *clientBoot {
	if status != http.StatusOK || r.URL.Path == "/_ops" {
		return nil
	}
	boot := &clientBoot{ServedAt: time.Now().UnixMilli()}
	switch {
	case r.URL.Path == "/":
		boot.Discover = s.bootDiscover(ctx, strings.TrimSpace(r.URL.Query().Get("college")) != "")
		boot.Recent = s.bootRecent(ctx)
	case r.URL.Path == "/course":
		boot.Recent = s.bootRecent(ctx)
		boot.CourseList = s.bootCourseList(ctx)
	case strings.HasPrefix(r.URL.Path, "/course/"):
		course := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/course/"))
		if course != "" {
			boot.Course = s.bootCourse(ctx, course)
		}
		boot.Recent = s.bootRecent(ctx)
	case strings.HasPrefix(r.URL.Path, "/teacher/"):
		if tid, err := parseTID(strings.TrimPrefix(r.URL.Path, "/teacher/")); err == nil {
			tid = s.db.ResolveTeacherTID(ctx, tid)
			boot.Teacher = s.bootTeacher(ctx, tid)
			if boot.Teacher != nil {
				boot.Comments = s.bootComments(ctx, tid)
			}
		}
	}
	if boot.Discover == nil && boot.Recent == nil && boot.Teacher == nil && boot.Comments == nil && boot.Course == nil && boot.CourseList == nil {
		return nil
	}
	return boot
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
		info.Title = "查老师 Pro · 浙江大学匿名教评与选课绩点平台"
		info.Description = "查询浙江大学教师评价、授课课程、点名情况和历史绩点，按姓名、拼音或学院查找老师，参考同学的匿名选课体验。"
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
		summary, err := cache.GetOrLoad(r.Context(), s.cache, key, 5*time.Minute, 0, func(ctx context.Context) (store.PageSummary, error) {
			return s.db.PageSummary(ctx, tid, course)
		})
		if errors.Is(err, store.ErrNotFound) {
			return pageInfo{}, 404
		}
		if err != nil {
			return pageInfo{}, 503
		}
		if tid > 0 {
			info.Title = summary.Name + " 教师评价与课程绩点 · 浙江大学 · 查老师 Pro"
			info.Description = fmt.Sprintf("查看浙江大学%s%s老师的 %d 条匿名评价、教学评分、点名情况和所授课程历史绩点。", summary.College, summary.Name, summary.Comments)
			for _, name := range summary.Related {
				info.Links = append(info.Links, pageLink{coursePath(name), name})
			}
		} else {
			info.Title = summary.Name + " 课程绩点与任课教师 · 浙江大学 · 查老师 Pro"
			info.Description = "查看浙江大学《" + summary.Name + "》不同任课教师的历史平均绩点、标准差、样本量与匿名教评。"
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

func (s *Server) servePage(w http.ResponseWriter, r *http.Request, index string) {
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
	if strings.HasPrefix(r.URL.Path, "/teacher/") {
		if tid, err := parseTID(strings.TrimPrefix(r.URL.Path, "/teacher/")); err == nil {
			if canonical := s.db.ResolveTeacherTID(r.Context(), tid); canonical != tid {
				http.Redirect(w, r, "/teacher/"+strconv.FormatInt(canonical, 10), http.StatusMovedPermanently)
				return
			}
		}
	}
	html, err := os.ReadFile(index)
	if err != nil {
		http.Error(w, "页面暂时不可用", 503)
		return
	}
	info, status := s.page(r)
	if status == 404 {
		info = pageInfo{Title: "页面未找到 · 查老师 Pro", Robots: "noindex, follow"}
	} else if status == 503 {
		w.Header().Set("Retry-After", "60")
		info = pageInfo{Title: "暂时无法获取页面 · 查老师 Pro", Robots: "noindex, follow"}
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
	if boot := s.bootForRequest(r.Context(), r, status); boot != nil {
		if raw, mErr := json.Marshal(boot); mErr == nil {
			script := append([]byte(`<script id="chalaoshi-boot" type="application/json">`), raw...)
			script = append(script, []byte(`</script>`)...)
			html = bytes.Replace(html, []byte(`<!--chalaoshi-boot-->`), script, 1)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(html)
}
