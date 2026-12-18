package models

import "time"

const (
	ActivityBidAdded   = "BID_ADDED"
	ActivityBidDeleted = "BID_DELETED"
	ActivitySmartMatch = "SMART_MATCH_RUN"
)

// ActivityLog records tender-level audit events (such as bids added/deleted) that persist even after hard deletes.
type ActivityLog struct {
	ID          uint      `gorm:"primarykey" json:"id"`
	ProjectID   uint      `gorm:"index:idx_activity_project_created,priority:1;not null" json:"project_id"`
	Action      string    `gorm:"type:varchar(40);not null;index" json:"action"`
	QuotationID *uint     `gorm:"index" json:"quotation_id,omitempty"`
	VendorName  string    `gorm:"type:varchar(255);not null;default:''" json:"vendor_name"`
	ActorUserID *uint     `gorm:"index" json:"actor_user_id,omitempty"`
	ActorName   string    `gorm:"type:varchar(200);not null;default:''" json:"actor_name"`
	ActorRole   string    `gorm:"type:varchar(30);not null;default:''" json:"actor_role"`
	Summary     string    `gorm:"type:text;not null;default:''" json:"summary"`
	CreatedAt   time.Time `gorm:"index:idx_activity_project_created,priority:2" json:"created_at"`
}
