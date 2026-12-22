package trade

import "time"

// 表映射（架构 §2.2 B 组；0003_trade_sessions 迁移）。
// 时间列统一为 UTC DATETIME(3)；金额列以“分”为单位。
// booking / booking_item / payment / refund / outbox_task / event_log 由 T10/T11 迁移建立，
// 本模块对这些表的读写全部通过 runtime 表存在性守卫的原始 SQL 完成（见 repo.go），
// 迁移未应用时安全降级（返回空结果/0）而不报错。

// Dish 是商户菜品库表映射。
type Dish struct {
	ID          string    `gorm:"column:id;primaryKey"`
	MerchantID  string    `gorm:"column:merchant_id"`
	Name        string    `gorm:"column:name"`
	Description *string   `gorm:"column:description"`
	Category    *string   `gorm:"column:category"`
	ImageURL    *string   `gorm:"column:image_url"`
	PriceFen    int       `gorm:"column:price_fen"`
	Status      string    `gorm:"column:status"`
	CreatedBy   *string   `gorm:"column:created_by"`
	CreatedAt   time.Time `gorm:"column:created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Dish) TableName() string { return "dish" }

// BusinessSession 是营业场次表映射。
type BusinessSession struct {
	ID               string     `gorm:"column:id;primaryKey"`
	MerchantID       string     `gorm:"column:merchant_id"`
	CityID           string     `gorm:"column:city_id"`
	Day              time.Time  `gorm:"column:day"`
	Title            *string    `gorm:"column:title"`
	StartAt          time.Time  `gorm:"column:start_at"`
	EndAt            time.Time  `gorm:"column:end_at"`
	Address          *string    `gorm:"column:address"`
	Lat              *float64   `gorm:"column:lat"`
	Lng              *float64   `gorm:"column:lng"`
	Status           string     `gorm:"column:status"`
	Note             *string    `gorm:"column:note"`
	RuleSnapshotJSON []byte     `gorm:"column:rule_snapshot_json"`
	PublishedAt      *time.Time `gorm:"column:published_at"`
	CancelledAt      *time.Time `gorm:"column:cancelled_at"`
	CancelReason     *string    `gorm:"column:cancel_reason"`
	Version          int        `gorm:"column:version"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (BusinessSession) TableName() string { return "business_session" }

// SessionMenuItem 是场次菜单项/库存表映射（库存唯一事实源为 sold_qty/capacity）。
type SessionMenuItem struct {
	ID                  string    `gorm:"column:id;primaryKey"`
	SessionID           string    `gorm:"column:session_id"`
	MerchantID          string    `gorm:"column:merchant_id"`
	DishID              string    `gorm:"column:dish_id"`
	NameSnapshot        string    `gorm:"column:name_snapshot"`
	DescriptionSnapshot *string   `gorm:"column:description_snapshot"`
	PriceFen            int       `gorm:"column:price_fen"`
	Capacity            int       `gorm:"column:capacity"`
	SoldQty             int       `gorm:"column:sold_qty"`
	IsSoldOut           bool      `gorm:"column:is_sold_out"`
	Status              string    `gorm:"column:status"`
	SortOrder           int       `gorm:"column:sort_order"`
	CreatedAt           time.Time `gorm:"column:created_at"`
	UpdatedAt           time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (SessionMenuItem) TableName() string { return "session_menu_item" }

// TimeSlot 是场次时段表映射（容量按订单维度计数：每单占 1）。
type TimeSlot struct {
	ID          string    `gorm:"column:id;primaryKey"`
	SessionID   string    `gorm:"column:session_id"`
	MerchantID  string    `gorm:"column:merchant_id"`
	StartTime   time.Time `gorm:"column:start_time"`
	EndTime     time.Time `gorm:"column:end_time"`
	Capacity    int       `gorm:"column:capacity"`
	ReservedQty int       `gorm:"column:reserved_qty"`
	Status      string    `gorm:"column:status"`
	CreatedAt   time.Time `gorm:"column:created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (TimeSlot) TableName() string { return "time_slot" }

// MerchantRow 是公开/归属校验所需的商户投影（只读）。
type MerchantRow struct {
	ID          string
	PlatformID  string
	CityID      string
	Name        string
	Category    *string
	Description *string
	Address     *string
	Lat         *float64
	Lng         *float64
	Status      string
}

// CityRow 是营业日计算所需的城市投影（只读）。
type CityRow struct {
	ID                     string
	Timezone               string
	BusinessDayCutoffHours int
}
