package models

import "time"

// ContractorInventoryItem stores a material/warehouse row owned by a specific contractor account.
// When a contractor uploads a PDF/document bid, extracted items are verified against this table.
type ContractorInventoryItem struct {
	ID             uint      `gorm:"primarykey" json:"id"`
	ContractorID   uint      `gorm:"not null;uniqueIndex:idx_contractor_inv_identity,priority:1;index" json:"contractor_id"`
	IdentityKey    string    `gorm:"type:varchar(320);not null;default:'';uniqueIndex:idx_contractor_inv_identity,priority:2" json:"-"`
	ItemCode       string    `gorm:"type:varchar(80);default:'';index" json:"item_code"`
	ItemName       string    `gorm:"type:varchar(255);not null" json:"item_name"`
	NormalizedName string    `gorm:"type:varchar(255);not null;index" json:"-"`
	Description    string    `gorm:"type:text;default:''" json:"description,omitempty"`
	Category       string    `gorm:"type:varchar(120);default:''" json:"category,omitempty"`
	Unit           string    `gorm:"type:varchar(50);not null" json:"unit"`
	StockQuantity  float64   `gorm:"type:decimal(14,2);not null;default:0" json:"stock_quantity"`
	UnitPrice      int64     `gorm:"not null;default:0" json:"unit_price"`
	Currency       string    `gorm:"type:varchar(10);not null;default:'TRY'" json:"currency"`
	IsAvailable    bool      `gorm:"not null;default:true" json:"is_available"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
