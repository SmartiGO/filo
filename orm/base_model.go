package orm

import "time"

type BaseModel struct {
	CreatedAt time.Time `gorm:"column:created_at;not null;default:CURRENT_TIMESTAMP;comment:'创建时间，记录该条数据的创建时间'"`
	CreatedBy uint64    `gorm:"column:created_by;not null;default:0;comment:'创建者账号ID，记录是哪个账号创建的'"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null;default:CURRENT_TIMESTAMP;comment:'更新时间，由业务侧维护'"`
	UpdatedBy uint64    `gorm:"column:updated_by;not null;default:0;comment:'修改者账号ID，记录最后一次是哪个账号修改的'"`
	DeletedAt time.Time `gorm:"column:deleted_at;not null;default:'1970-01-01 08:00:01';comment:'删除时间，默认值表示未删除'"`
	DeletedBy uint64    `gorm:"column:deleted_by;not null;default:0;comment:'删除者账号ID，记录是哪个账号删除的'"`
	SystemAt  time.Time `gorm:"column:system_at;not null;default:CURRENT_TIMESTAMP on update CURRENT_TIMESTAMP;comment:'系统修改时间，由数据库自行维护'"`
	IsDeleted bool      `gorm:"column:is_deleted;not null;default:false;comment:'软删除标记，0=未删除，1=已删除'"`
}
