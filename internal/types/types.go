package types

import (
	"time"
)

// Tag 表示滴答清单中的一个标签
type Tag struct {
	Name      *string `json:"name,omitempty"`
	RawName   *string `json:"rawName,omitempty"`
	Label     *string `json:"label,omitempty"`
	SortOrder *int    `json:"sortOrder,omitempty"`
	SortType  *string `json:"sortType,omitempty"`
	Color     *string `json:"color,omitempty"`
	Etag      *string `json:"etag,omitempty"`
	Type      *string `json:"type,omitempty"`
}

// Project 表示滴答清单中的一个项目（清单）
type Project struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	IsOwner              *bool   `json:"isOwner,omitempty"`
	Color                *string `json:"color,omitempty"`
	SortOrder            *int    `json:"sortOrder,omitempty"`
	SortOption           *string `json:"sortOption,omitempty"`
	SortType             *string `json:"sortType,omitempty"`
	UserCount            *int    `json:"userCount,omitempty"`
	Etag                 *string `json:"etag,omitempty"`
	ModifiedTime         *string `json:"modifiedTime,omitempty"`
	InAll                *bool   `json:"inAll,omitempty"`
	ShowType             *string `json:"showType,omitempty"`
	Muted                *bool   `json:"muted,omitempty"`
	ReminderType         *string `json:"reminderType,omitempty"`
	Closed               *bool   `json:"closed,omitempty"`
	Transferred          *bool   `json:"transferred,omitempty"`
	GroupID              *string `json:"groupId,omitempty"`
	ViewMode             *string `json:"viewMode,omitempty"`
	NotificationOptions  *string `json:"notificationOptions,omitempty"`
	TeamID               *string `json:"teamId,omitempty"`
	Permission           *string `json:"permission,omitempty"`
	Kind                 *string `json:"kind,omitempty"` // NOTE/TASK/TEXT
	Timeline             *string `json:"timeline,omitempty"`
	NeedAudit            *bool   `json:"needAudit,omitempty"`
	BarcodeNeedAudit     *bool   `json:"barcodeNeedAudit,omitempty"`
	OpenToTeam           *bool   `json:"openToTeam,omitempty"`
	TeamMemberPermission *string `json:"teamMemberPermission,omitempty"`
	Source               *string `json:"source,omitempty"`
	Columns              []Column `json:"columns,omitempty"`
}

// Column 表示滴答清单项目中的一个列
type Column struct {
	ID           *string  `json:"id"`
	ProjectID    *string  `json:"projectId"`
	Name         *string  `json:"name"`
	SortOrder    *int64  `json:"sortOrder,omitempty"`
	CreatedTime  *string `json:"createdTime,omitempty"`
	ModifiedTime *string `json:"modifiedTime,omitempty"`
}

// Task 表示滴答清单中的一个任务
type Task struct {
	ID            *string    `json:"id,omitempty"`
	Title         *string    `json:"title,omitempty"`
	ProjectID     *string    `json:"projectId,omitempty"`
	StartDate     *string    `json:"startDate,omitempty"`
	Items         []TaskItem `json:"items,omitempty"`
	ExDate        []string   `json:"exDate,omitempty"`
	DueDate       *string    `json:"dueDate,omitempty"`
	Priority      *int       `json:"priority,omitempty"`
	IsAllDay      *bool      `json:"isAllDay,omitempty"`
	RepeatFlag    *string    `json:"repeatFlag,omitempty"`
	Progress      *int       `json:"progress,omitempty"`
	Assignee      *string    `json:"assignee,omitempty"`
	SortOrder     *float64   `json:"sortOrder,omitempty"`
	IsFloating    *bool      `json:"isFloating,omitempty"`
	Status        *int       `json:"status,omitempty"`
	Kind          *string    `json:"kind,omitempty"`
	CreatedTime   *string    `json:"createdTime,omitempty"`
	ModifiedTime  *string    `json:"modifiedTime,omitempty"`
	CompletedTime *string    `json:"completedTime,omitempty"`
	Tags          []string   `json:"tags,omitempty"`
	TimeZone      *string    `json:"timeZone,omitempty"`
	Content       *string    `json:"content,omitempty"`
	Desc          *string    `json:"desc,omitempty"`
	ChildIDs      []string   `json:"childIds,omitempty"`
	ParentID      *string    `json:"parentId,omitempty"`
	ColumnID      *string    `json:"columnId,omitempty"` // 添加列ID字段
	// 预处理后的时间字段
	ProcessedStartDate *time.Time `json:"-"`
	ProcessedDueDate   *time.Time `json:"-"`
}

// TaskItem 表示任务中的子项
type TaskItem struct {
	Title         *string `json:"title,omitempty"`
	Status        *int    `json:"status,omitempty"`
	CompletedTime *string `json:"completedTime,omitempty"`
}

// Habit 表示滴答清单中的一个习惯
type Habit struct {
	ID              *string  `json:"id,omitempty"`
	Name            *string  `json:"name,omitempty"`
	IconRes         *string  `json:"iconRes,omitempty"`
	Color           *string  `json:"color,omitempty"`
	SortOrder       *int     `json:"sortOrder,omitempty"`
	Status          *int     `json:"status,omitempty"`
	Encouragement   *string  `json:"encouragement,omitempty"`
	TotalCheckIns   *int     `json:"totalCheckIns,omitempty"`
	CreatedTime     *string  `json:"createdTime,omitempty"`
	ModifiedTime    *string  `json:"modifiedTime,omitempty"`
	ArchivedTime    *string  `json:"archivedTime,omitempty"`
	Type            *string  `json:"type,omitempty"`
	Goal            *float64 `json:"goal,omitempty"` // 修改：从 *int 改为 *float64 以支持浮点数
	Step            *float64 `json:"step,omitempty"`
	Unit            *string  `json:"unit,omitempty"`
	Etag            *string  `json:"etag,omitempty"`
	RepeatRule      *string  `json:"repeatRule,omitempty"`
	RecordEnable    *bool    `json:"recordEnable,omitempty"`
	SectionID       *string  `json:"sectionId,omitempty"`
	TargetDays      *int     `json:"targetDays,omitempty"`
	TargetStartDate *int     `json:"targetStartDate,omitempty"`
	CompletedCycles *int     `json:"completedCycles,omitempty"`
	ExDates         []string `json:"exDates,omitempty"`
	Style           *int     `json:"style,omitempty"`
}

// MemosAttachment 表示 Memos 26.x 附件元数据
type MemosAttachment struct {
	Name     string `json:"name"`
	Filename string `json:"filename"`
	Type     string `json:"type"`
	Size     string `json:"size"`
}

// Memos 表示 Memos 26.x 的一条记录（/api/memos 返回结构）
type Memos struct {
	Name        string            `json:"name"`
	Creator     string            `json:"creator"`
	Content     string            `json:"content"`
	Visibility  string            `json:"visibility"`
	State       string            `json:"state"`
	Pinned      bool              `json:"pinned"`
	Parent      string            `json:"parent"`
	Attachments []MemosAttachment `json:"attachments"`
	Tags        []string          `json:"tags"`
	CreateTime  string            `json:"createTime"`
	UpdateTime  string            `json:"updateTime"`
}

// MemosListResponse 表示 GET /api/memos 的响应结构
type MemosListResponse struct {
	Memos         []Memos `json:"memos"`
	NextPageToken string  `json:"nextPageToken"`
}

// HabitCheckin 表示习惯打卡记录
type HabitCheckin struct {
	CheckinStamp *int    `json:"checkinStamp,omitempty"`
	Status       *int    `json:"status,omitempty"`
	CheckinTime  *string `json:"checkinTime,omitempty"`
}

// HabitCheckinsResponse 表示习惯打卡响应
type HabitCheckinsResponse struct {
	Checkins map[string][]HabitCheckin `json:"checkins,omitempty"`
}
