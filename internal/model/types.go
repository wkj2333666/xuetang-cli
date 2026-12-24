package model

import (
	"fmt"
	"time"
)

// Semantic exit codes for CLI and Agent consumers.
const (
	ExitOK           = 0
	ExitError        = 1
	ExitUsage        = 2
	ExitAuthRequired = 3
	ExitDoubleAuth   = 4
	ExitCaptcha      = 5
	ExitNetwork      = 6
	ExitNotFound     = 7
)

// ErrorCode identifies machine-readable error categories.
type ErrorCode string

const (
	ErrInternal             ErrorCode = "INTERNAL_ERROR"
	ErrInvalidArgs          ErrorCode = "INVALID_ARGS"
	ErrAuthRequired         ErrorCode = "AUTH_REQUIRED"
	ErrBadCredential        ErrorCode = "BAD_CREDENTIAL"
	ErrDoubleAuthRequired   ErrorCode = "DOUBLE_AUTH_REQUIRED"
	ErrCaptchaRequired      ErrorCode = "CAPTCHA_REQUIRED"
	ErrNetwork              ErrorCode = "NETWORK_ERROR"
	ErrUpstream             ErrorCode = "UPSTREAM_ERROR"
	ErrNotFound             ErrorCode = "NOT_FOUND"
	ErrAmbiguousCourse      ErrorCode = "AMBIGUOUS_COURSE"
	ErrConfirmationRequired ErrorCode = "CONFIRMATION_REQUIRED"
	ErrOperationFailed      ErrorCode = "OPERATION_FAILED"
)

// AppError is a structured, agent-friendly error with exit code and recovery hint.
type AppError struct {
	Code      ErrorCode `json:"code"`
	Message   string    `json:"message"`
	ExitCode  int       `json:"-"`
	Retryable bool      `json:"retryable"`
	Hint      string    `json:"hint,omitempty"`
	Details   any       `json:"details,omitempty"`
	Cause     error     `json:"-"`
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s (%v)", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// NewAppError constructs a structured AppError with a sensible default exit code.
func NewAppError(code ErrorCode, message string) *AppError {
	return &AppError{
		Code:     code,
		Message:  message,
		ExitCode: ExitCodeFor(code),
	}
}

// ExitCodeFor maps an ErrorCode to its semantic process exit code.
func ExitCodeFor(code ErrorCode) int {
	switch code {
	case ErrInvalidArgs, ErrConfirmationRequired:
		return ExitUsage
	case ErrAuthRequired, ErrBadCredential:
		return ExitAuthRequired
	case ErrDoubleAuthRequired:
		return ExitDoubleAuth
	case ErrCaptchaRequired:
		return ExitCaptcha
	case ErrNetwork, ErrUpstream:
		return ExitNetwork
	case ErrNotFound, ErrAmbiguousCourse:
		return ExitNotFound
	default:
		return ExitError
	}
}

// Envelope is the unified JSON response wrapper for all CLI commands.
type Envelope struct {
	OK    bool           `json:"ok"`
	Data  any            `json:"data,omitempty"`
	Meta  map[string]any `json:"meta,omitempty"`
	Error *AppError      `json:"error,omitempty"`
}

// CourseType distinguishes student vs teacher/TA perspective.
type CourseType string

const (
	CourseTypeStudent CourseType = "student"
	CourseTypeTeacher CourseType = "teacher"
)

// Language represents Web Learning display language.
type Language string

const (
	LanguageZH Language = "zh"
	LanguageEN Language = "en"
)

// ContentType identifies Web Learning content kinds.
type ContentType string

const (
	ContentNotification  ContentType = "notification"
	ContentFile          ContentType = "file"
	ContentHomework      ContentType = "homework"
	ContentDiscussion    ContentType = "discussion"
	ContentQuestion      ContentType = "question"
	ContentQuestionnaire ContentType = "questionnaire"
)

// SemesterType classifies academic terms.
type SemesterType string

const (
	SemesterFall    SemesterType = "fall"
	SemesterSpring  SemesterType = "spring"
	SemesterSummer  SemesterType = "summer"
	SemesterUnknown SemesterType = "unknown"
)

// Auth / fingerprint / session models.

type DoubleAuthMethod string

const (
	DoubleAuthWeChat DoubleAuthMethod = "wechat"
	DoubleAuthMobile DoubleAuthMethod = "mobile"
	DoubleAuthTOTP   DoubleAuthMethod = "totp"
)

type DoubleAuthChallenge struct {
	SessionID   string             `json:"session_id,omitempty"`
	Approaches  []DoubleAuthMethod `json:"approaches"`
	MaskedPhone string             `json:"masked_phone,omitempty"`
	HasWeChat   bool               `json:"has_wechat"`
	HasTOTP     bool               `json:"has_totp"`
	CreatedAt   time.Time          `json:"created_at"`
}

type StoredCookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Path     string    `json:"path,omitempty"`
	Domain   string    `json:"domain,omitempty"`
	Expires  time.Time `json:"expires,omitempty"`
	Secure   bool      `json:"secure,omitempty"`
	HttpOnly bool      `json:"http_only,omitempty"`
}

type FingerprintState struct {
	FingerPrint    string    `json:"finger_print"`
	FingerGenPrint string    `json:"finger_gen_print,omitempty"`
	DeviceName     string    `json:"device_name,omitempty"`
	TrustedAt      time.Time `json:"trusted_at,omitempty"`
}

type SessionState struct {
	CSRFToken string                    `json:"csrf_token,omitempty"`
	Language  Language                  `json:"language,omitempty"`
	Cookies   map[string][]StoredCookie `json:"cookies,omitempty"`
	UpdatedAt time.Time                 `json:"updated_at,omitempty"`
}

type PendingDoubleAuth struct {
	Challenge     DoubleAuthChallenge       `json:"challenge"`
	Username      string                    `json:"username,omitempty"`
	IDBaseURL     string                    `json:"id_base_url,omitempty"`
	LearnBaseURL  string                    `json:"learn_base_url,omitempty"`
	FingerPrint   string                    `json:"finger_print,omitempty"`
	Cookies       map[string][]StoredCookie `json:"cookies,omitempty"`
	SelectedType  DoubleAuthMethod          `json:"selected_type,omitempty"`
	CodeSentAt    time.Time                 `json:"code_sent_at,omitempty"`
}

type ProfileConfig struct {
	Username      string   `json:"username,omitempty"`
	Password      string   `json:"password,omitempty"`
	TOTPSecret    string   `json:"totp_secret,omitempty"`
	IDBaseURL     string   `json:"id_base_url,omitempty"`
	LearnBaseURL  string   `json:"learn_base_url,omitempty"`
	RegistrarURL  string   `json:"registrar_url,omitempty"`
	DefaultRole   CourseType `json:"default_role,omitempty"`
	DefaultLang   Language `json:"default_lang,omitempty"`
}

type AuthStatus struct {
	Profile            string    `json:"profile"`
	Authenticated      bool      `json:"authenticated"`
	SessionValid       bool      `json:"session_valid"`
	HasFingerPrint     bool      `json:"has_finger_print"`
	HasFingerGenPrint  bool      `json:"has_finger_gen_print"`
	TrustedAt          *time.Time `json:"trusted_at,omitempty"`
	PendingDoubleAuth  bool      `json:"pending_double_auth"`
	HasSavedUsername   bool      `json:"has_saved_username"`
	HasSavedPassword   bool      `json:"has_saved_password"`
	User               *UserInfo `json:"user,omitempty"`
	Language           Language  `json:"language,omitempty"`
}

// Web Learning domain models.

type UserInfo struct {
	Name       string   `json:"name"`
	Department string   `json:"department"`
	Language   Language `json:"language,omitempty"`
}

type SemesterInfo struct {
	ID        string       `json:"id"`
	StartDate string       `json:"start_date"`
	EndDate   string       `json:"end_date"`
	StartYear int          `json:"start_year"`
	EndYear   int          `json:"end_year"`
	Type      SemesterType `json:"type"`
}

type CourseInfo struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	ChineseName     string     `json:"chinese_name"`
	EnglishName     string     `json:"english_name,omitempty"`
	TimeAndLocation []string   `json:"time_and_location,omitempty"`
	URL             string     `json:"url"`
	TeacherName     string     `json:"teacher_name,omitempty"`
	TeacherNumber   string     `json:"teacher_number,omitempty"`
	CourseNumber    string     `json:"course_number"`
	CourseIndex     int        `json:"course_index"`
	CourseType      CourseType `json:"course_type"`
}

type RemoteFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DownloadURL string `json:"download_url"`
	PreviewURL  string `json:"preview_url,omitempty"`
	Size        string `json:"size,omitempty"`
}

type Notification struct {
	ID              string      `json:"id"`
	CourseID        string      `json:"course_id,omitempty"`
	CourseName      string      `json:"course_name,omitempty"`
	Title           string      `json:"title"`
	Content         string      `json:"content"`
	ContentHTML     string      `json:"content_html,omitempty"`
	HasRead         bool        `json:"has_read"`
	URL             string      `json:"url"`
	MarkedImportant bool        `json:"marked_important"`
	PublishTime     time.Time   `json:"publish_time"`
	Publisher       string      `json:"publisher"`
	ExpireTime      *time.Time  `json:"expire_time,omitempty"`
	IsFavorite      bool        `json:"is_favorite"`
	Comment         string      `json:"comment,omitempty"`
	Attachment      *RemoteFile `json:"attachment,omitempty"`
}

type FileCategory struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	CreationTime time.Time `json:"creation_time"`
}

type CourseFile struct {
	ID              string        `json:"id"`
	FileID          string        `json:"file_id"`
	CourseID        string        `json:"course_id,omitempty"`
	CourseName      string        `json:"course_name,omitempty"`
	Category        *FileCategory `json:"category,omitempty"`
	RawSize         int64         `json:"raw_size"`
	Size            string        `json:"size"`
	Title           string        `json:"title"`
	Description     string        `json:"description,omitempty"`
	UploadTime      time.Time     `json:"upload_time"`
	PublishTime     time.Time     `json:"publish_time"`
	DownloadURL     string        `json:"download_url"`
	PreviewURL      string        `json:"preview_url,omitempty"`
	IsNew           bool          `json:"is_new"`
	MarkedImportant bool          `json:"marked_important"`
	VisitCount      int           `json:"visit_count"`
	DownloadCount   int           `json:"download_count"`
	FileType        string        `json:"file_type,omitempty"`
	IsFavorite      *bool         `json:"is_favorite,omitempty"`
	Comment         string        `json:"comment,omitempty"`
}

type ExcellentHomework struct {
	ID                  string      `json:"id"`
	BaseID              string      `json:"base_id"`
	Title               string      `json:"title"`
	URL                 string      `json:"url"`
	CompletionType      int         `json:"completion_type"`
	AuthorID            string      `json:"author_id,omitempty"`
	AuthorName          string      `json:"author_name,omitempty"`
	AuthorAnonymous     bool        `json:"author_anonymous"`
	Description         string      `json:"description,omitempty"`
	DescriptionHTML     string      `json:"description_html,omitempty"`
	AnswerContent       string      `json:"answer_content,omitempty"`
	AnswerContentHTML   string      `json:"answer_content_html,omitempty"`
	SubmittedContent    string      `json:"submitted_content,omitempty"`
	SubmittedHTML       string      `json:"submitted_html,omitempty"`
	Attachment          *RemoteFile `json:"attachment,omitempty"`
	AnswerAttachment    *RemoteFile `json:"answer_attachment,omitempty"`
	SubmittedAttachment *RemoteFile `json:"submitted_attachment,omitempty"`
	GradeAttachment     *RemoteFile `json:"grade_attachment,omitempty"`
}

type Homework struct {
	ID                     string              `json:"id"`
	BaseID                 string              `json:"base_id"`
	CourseID               string              `json:"course_id,omitempty"`
	CourseName             string              `json:"course_name,omitempty"`
	Title                  string              `json:"title"`
	Deadline               time.Time           `json:"deadline"`
	LateSubmissionDeadline *time.Time          `json:"late_submission_deadline,omitempty"`
	URL                    string              `json:"url"`
	SubmitURL              string              `json:"submit_url"`
	CompletionType         int                 `json:"completion_type"`
	SubmissionType         int                 `json:"submission_type"`
	Submitted              bool                `json:"submitted"`
	Graded                 bool                `json:"graded"`
	IsLateSubmission       bool                `json:"is_late_submission"`
	SubmitTime             *time.Time          `json:"submit_time,omitempty"`
	Grade                  *float64            `json:"grade,omitempty"`
	GradeLevel             string              `json:"grade_level,omitempty"`
	GradeTime              *time.Time          `json:"grade_time,omitempty"`
	GraderName             string              `json:"grader_name,omitempty"`
	GradeContent           string              `json:"grade_content,omitempty"`
	IsFavorite             bool                `json:"is_favorite"`
	Comment                string              `json:"comment,omitempty"`
	Description            string              `json:"description,omitempty"`
	DescriptionHTML        string              `json:"description_html,omitempty"`
	AnswerContent          string              `json:"answer_content,omitempty"`
	AnswerContentHTML      string              `json:"answer_content_html,omitempty"`
	SubmittedContent       string              `json:"submitted_content,omitempty"`
	SubmittedHTML          string              `json:"submitted_html,omitempty"`
	Attachment             *RemoteFile         `json:"attachment,omitempty"`
	AnswerAttachment       *RemoteFile         `json:"answer_attachment,omitempty"`
	SubmittedAttachment    *RemoteFile         `json:"submitted_attachment,omitempty"`
	GradeAttachment        *RemoteFile         `json:"grade_attachment,omitempty"`
	ExcellentHomeworks     []ExcellentHomework `json:"excellent_homeworks,omitempty"`
}

type HomeworkTA struct {
	ID                     string     `json:"id"`
	CourseID               string     `json:"course_id,omitempty"`
	CourseName             string     `json:"course_name,omitempty"`
	Index                  int        `json:"index"`
	Title                  string     `json:"title"`
	Description            string     `json:"description,omitempty"`
	DescriptionHTML        string     `json:"description_html,omitempty"`
	PublisherID            string     `json:"publisher_id,omitempty"`
	PublishTime            time.Time  `json:"publish_time"`
	StartTime              time.Time  `json:"start_time"`
	Deadline               time.Time  `json:"deadline"`
	LateSubmissionDeadline *time.Time `json:"late_submission_deadline,omitempty"`
	URL                    string     `json:"url"`
	CompletionType         int        `json:"completion_type"`
	SubmissionType         int        `json:"submission_type"`
	GradedCount            int        `json:"graded_count"`
	SubmittedCount         int        `json:"submitted_count"`
	UnsubmittedCount       int        `json:"unsubmitted_count"`
}

type Discussion struct {
	ID              string    `json:"id"`
	CourseID        string    `json:"course_id,omitempty"`
	CourseName      string    `json:"course_name,omitempty"`
	BoardID         string    `json:"board_id"`
	Title           string    `json:"title"`
	PublisherName   string    `json:"publisher_name"`
	PublishTime     time.Time `json:"publish_time"`
	LastReplierName string    `json:"last_replier_name,omitempty"`
	LastReplyTime   time.Time `json:"last_reply_time"`
	VisitCount      int       `json:"visit_count"`
	ReplyCount      int       `json:"reply_count"`
	IsFavorite      bool      `json:"is_favorite"`
	Comment         string    `json:"comment,omitempty"`
	URL             string    `json:"url"`
}

type DiscussionBoard struct {
	BoardID string `json:"board_id"`
	Title   string `json:"title"`
}

type Question struct {
	ID              string    `json:"id"`
	CourseID        string    `json:"course_id,omitempty"`
	CourseName      string    `json:"course_name,omitempty"`
	Title           string    `json:"title"`
	Question        string    `json:"question"`
	QuestionHTML    string    `json:"question_html,omitempty"`
	PublisherName   string    `json:"publisher_name"`
	PublishTime     time.Time `json:"publish_time"`
	LastReplierName string    `json:"last_replier_name,omitempty"`
	LastReplyTime   time.Time `json:"last_reply_time"`
	VisitCount      int       `json:"visit_count"`
	ReplyCount      int       `json:"reply_count"`
	IsFavorite      bool      `json:"is_favorite"`
	Comment         string    `json:"comment,omitempty"`
	URL             string    `json:"url"`
}

type QuestionnaireOption struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	Title string `json:"title"`
}

type QuestionnaireDetail struct {
	ID       string                `json:"id"`
	Index    int                   `json:"index"`
	Type     string                `json:"type"`
	Required bool                  `json:"required"`
	Title    string                `json:"title"`
	Score    *float64              `json:"score,omitempty"`
	Options  []QuestionnaireOption `json:"options,omitempty"`
}

type Questionnaire struct {
	ID           string                `json:"id"`
	CourseID     string                `json:"course_id,omitempty"`
	CourseName   string                `json:"course_name,omitempty"`
	Type         string                `json:"type"`
	Title        string                `json:"title"`
	StartTime    time.Time             `json:"start_time"`
	EndTime      time.Time             `json:"end_time"`
	UploadTime   time.Time             `json:"upload_time"`
	UploaderID   string                `json:"uploader_id,omitempty"`
	UploaderName string                `json:"uploader_name,omitempty"`
	SubmitTime   *time.Time            `json:"submit_time,omitempty"`
	IsFavorite   bool                  `json:"is_favorite"`
	Comment      string                `json:"comment,omitempty"`
	URL          string                `json:"url"`
	Detail       []QuestionnaireDetail `json:"detail,omitempty"`
}

type Student struct {
	StudentID   string `json:"student_id"`
	RealName    string `json:"real_name"`
	Gender      string `json:"gender,omitempty"`
	ClassName   string `json:"class_name,omitempty"`
	StudentType string `json:"student_type,omitempty"`
	Department  string `json:"department,omitempty"`
	PhoneNumber string `json:"phone_number,omitempty"`
	Email       string `json:"email,omitempty"`
	Nationality string `json:"nationality,omitempty"`
}

type FavoriteItem struct {
	ID         string      `json:"id"`
	ItemID     string      `json:"item_id"`
	Type       ContentType `json:"type"`
	Title      string      `json:"title"`
	Time       time.Time   `json:"time"`
	State      string      `json:"state,omitempty"`
	Extra      string      `json:"extra,omitempty"`
	SemesterID string      `json:"semester_id"`
	CourseID   string      `json:"course_id"`
	Pinned     bool        `json:"pinned"`
	PinnedTime *time.Time  `json:"pinned_time,omitempty"`
	Comment    string      `json:"comment,omitempty"`
	AddedTime  time.Time   `json:"added_time"`
}

type CommentItem struct {
	ID          string      `json:"id"`
	ItemID      string      `json:"item_id"`
	Type        ContentType `json:"type"`
	Content     string      `json:"content"`
	ContentHTML string      `json:"content_html,omitempty"`
	Title       string      `json:"title"`
	SemesterID  string      `json:"semester_id"`
	CourseID    string      `json:"course_id"`
	CommentTime time.Time   `json:"comment_time"`
}

type CalendarEvent struct {
	Location   string `json:"location"`
	Status     string `json:"status"`
	StartTime  string `json:"start_time"`
	EndTime    string `json:"end_time"`
	Date       string `json:"date"`
	CourseName string `json:"course_name"`
}

type DownloadResult struct {
	URL       string `json:"url"`
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	Skipped   bool   `json:"skipped,omitempty"`
	FileName  string `json:"file_name,omitempty"`
}

type SyncResult struct {
	CourseID   string           `json:"course_id"`
	CourseName string           `json:"course_name"`
	OutputDir  string           `json:"output_dir"`
	Downloaded int              `json:"downloaded"`
	Skipped    int              `json:"skipped"`
	Failed     int              `json:"failed"`
	Files      []DownloadResult `json:"files"`
	Errors     []string         `json:"errors,omitempty"`
}

type SubmitPreview struct {
	HomeworkID       string `json:"homework_id"`
	ContentLength    int    `json:"content_length"`
	ContentPreview   string `json:"content_preview,omitempty"`
	AttachmentPath   string `json:"attachment_path,omitempty"`
	AttachmentName   string `json:"attachment_name,omitempty"`
	AttachmentBytes  int64  `json:"attachment_bytes,omitempty"`
	RemoveAttachment bool   `json:"remove_attachment"`
	DryRun           bool   `json:"dry_run"`
}

type OverviewHomeworkItem struct {
	Homework
	TimeRemaining string `json:"time_remaining"`
	Urgency       string `json:"urgency"` // overdue, critical, soon, upcoming
}

type OverviewReport struct {
	Semester              string                 `json:"semester"`
	CourseCount           int                    `json:"course_count"`
	PendingHomeworks      []OverviewHomeworkItem `json:"pending_homeworks"`
	UnreadNotices         []Notification         `json:"unread_notices"`
	NewFiles              []CourseFile           `json:"new_files"`
	OngoingQuestionnaires []Questionnaire        `json:"ongoing_questionnaires"`
	Warnings              []string               `json:"warnings,omitempty"`
}
