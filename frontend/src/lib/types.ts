export interface TeacherHit {
  tid: string;
  name: string;
  namePinyin?: string;
  college: string;
  title?: string;
  score: string;
  ratingCount?: number;
  commentCount?: number;
  rollCallRate?: string;
  topCourses?: string[];
  source?: 'upstream' | 'local';
}

export interface CourseGPA {
  name: string;
  code?: string;
  college?: string;
  credits?: number | null;
  category?: string;
  certTypes?: string[];
  recentTerms?: string[];
  gpa: string;
  count: string;
  gpaMean?: number | null;
  gpaStd?: number | null;
  sampleCount?: number;
  source?: string;
}

export interface ScoreBucket {
  score: number;
  count: number;
}

export interface TagCount {
  tag: string;
  count: number;
}

export interface ViewerRating {
  score: number | null;
  rollCall: number; // -1, 0, 1
}

export interface TeacherBreakdown {
  upstreamScore: number | null;
  upstreamRatingCount: number;
  upstreamRollCallRate: number | null;
  upstreamCommentCount: number;
  localScore: number | null;
  localRatingCount: number;
  localRollCallYes: number;
  localRollCallNo: number;
  localCommentCount: number;
}

export interface SectionTermOption {
  term: string;
  termLabel: string;
  count: number;
}

export interface CourseSection {
  xkkh: string;
  term: string;
  termLabel: string;
  subTerm?: string;
  courseCode?: string;
  courseName?: string;
  teacherNames: string[];
  teacherTids?: string[];
  college?: string;
  credits?: number | null;
  weeklyHours?: string;
  schedule?: string;
  location?: string;
  campus?: string;
  examTime?: string;
  midtermTime?: string;
  enrolled?: number;
  majorTarget?: string;
}

export interface SectionsPage {
  term: string;
  terms: SectionTermOption[];
  total: number;
  sections: CourseSection[];
}

export interface TeacherDetail {
  tid: string;
  name: string;
  namePinyin: string;
  college: string;
  title: string;
  department: string;
  email: string;
  office: string;
  researchAreas: string;
  bio: string;
  source: 'upstream' | 'local' | 'catalog';
  score: string;
  scoreNum: number | null;
  ratingCount: number;
  rollCallRate: string;
  rollCallRateNum: number | null;
  commentCount: number;
  viewCount: number;
  lastSyncedAt: string | null;
  detailSynced: boolean;
  commentsSynced: boolean;
  courses: CourseGPA[];
  sectionTerms?: SectionTermOption[];
  totalSections?: number;
  sections?: CourseSection[];
  breakdown: TeacherBreakdown;
  scoreDistribution: ScoreBucket[];
  topTags: TagCount[];
  viewerRating?: ViewerRating | null;
}

export interface CommentItem {
  id: number;
  tid: string;
  source: 'upstream' | 'local';
  courseName?: string;
  content: string;
  tags: string[];
  likes: number;
  dislikes: number;
  netVotes: number;
  date: string;
  viewerVote: number; // -1, 0, 1
}

export interface CommentPage {
  tid: string;
  sort: CommentSort;
  total: number;
  offset: number;
  limit: number;
  comments: CommentItem[];
}

export interface CourseCatalogEntry {
  term: string;
  termLabel: string;
  code: string;
  oldCode?: string;
  displayCode?: string;
  name: string;
  credits?: number | null;
  weeklyHours?: string;
  college?: string;
  category?: string;
  generalGroup?: string;
  generalBadge?: string;
  certTypes?: string[];
  programTags?: string[];
  hasPrerequisite?: boolean;
  subTerm?: string;
}

export interface CourseHit {
  id: number;
  name: string;
  englishName?: string;
  code?: string;
  oldCode?: string;
  codes?: string[];
  college?: string;
  credits?: number | null;
  weeklyHours?: string;
  category?: string;
  generalGroup?: string;
  generalBadge?: string;
  certTypes?: string[];
  programTags?: string[];
  hasPrerequisite?: boolean | null;
  status?: string;
  latestTerm?: string;
  subTerm?: string;
  teacherCount: number;
  gpaTeacherCount?: number;
  variantCount?: number;
  avgGpa?: number | null;
  source: string;
}

export interface CourseTeacherRow {
  teacher: string;
  tid?: string;
  college?: string;
  score: string;
  scoreNum?: number | null;
  rollCallRate: string;
  commentCount: number;
  gpa: string;
  gpaMean?: number | null;
  gpaStd?: number | null;
  count: string;
  sampleCount: number;
  recentTerms?: string[];
  variant?: string;
  source: string;
}

export interface CourseDetailResult {
  course: string;
  englishName?: string;
  code?: string;
  oldCode?: string;
  codes?: string[];
  college?: string;
  credits?: number | null;
  weeklyHours?: string;
  totalHours?: string;
  courseType?: string;
  category?: string;
  generalGroup?: string;
  generalBadge?: string;
  certTypes?: string[];
  programTags?: string[];
  hasPrerequisite?: boolean | null;
  prerequisites?: string;
  allowExempt?: string;
  allowMakeup?: string;
  recommendedGrade?: string;
  textbooks?: string;
  status?: string;
  termsOffered?: string[];
  firstTerm?: string;
  latestTerm?: string;
  subTerm?: string;
  offerings?: CourseCatalogEntry[];
  sectionTerms?: SectionTermOption[];
  totalSections?: number;
  sections?: CourseSection[];
  variants?: string[];
  rows: CourseTeacherRow[];
}

export interface TeacherListResult {
  teachers: TeacherHit[];
  courses?: CourseHit[];
  total: number;
  hasMore: boolean;
  limit: number;
  offset: number;
}

export interface CourseListResult {
  query: string;
  courses: CourseHit[];
  total?: number;
  hasMore?: boolean;
  limit?: number;
  offset?: number;
}

export interface CollegeStat {
  name: string;
  teacherCount: number;
}

export interface SiteStats {
  teachers: number;
  courses: number;
  comments: number;
  ratings: number;
  visits: number;
  queries: number;
}

export interface SuggestResult {
  teachers: TeacherHit[];
  courses: CourseHit[];
  colleges: string[];
}

export interface DiscoverResult {
  topRated: TeacherHit[];
  mostCommented: TeacherHit[];
  recentActive: TeacherHit[];
  hotCourses: CourseHit[];
  colleges: CollegeStat[];
  stats: SiteStats;
}

export interface RecentQueries {
  teachers: Array<{ tid?: string; name: string; college?: string }>;
  courses: Array<{ course: string }>;
}

export interface SiteConfig {
  turnstileEnabled: boolean;
  turnstileSiteKey: string;
  syncEnabled: boolean;
  campusWriteRequired: boolean;
  isZjuCampus: boolean;
  campusVerified: boolean;
  clientIp: string;
  clientIpLocation?: string;
  stats: SiteStats;
}

export interface Announcement {
  id: number;
  level: 'info' | 'update' | 'notice';
  title: string;
  body: string;
  linkUrl?: string;
  pinned: boolean;
  createdAt: string;
}

export type CommentSort = 'time' | 'rate';
