package models

import "time"

type ProjectParticipant struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ProjectID uint      `gorm:"not null;uniqueIndex:idx_project_user_participant,priority:1;index" json:"project_id"`
	UserID    uint      `gorm:"not null;uniqueIndex:idx_project_user_participant,priority:2;index" json:"user_id"`
	JoinedAt  time.Time `gorm:"not null;autoCreateTime" json:"joined_at"`
}
