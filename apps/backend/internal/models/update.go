package models

import "time"

type UpdateMode string

const (
	UpdateOff    UpdateMode = "off"
	UpdateNotify UpdateMode = "notify"
	UpdateAuto   UpdateMode = "auto"
)

func (m UpdateMode) Valid() bool { return m == UpdateOff || m == UpdateNotify || m == UpdateAuto }

type UpdateModeRequest struct {
	Mode UpdateMode `json:"mode"`
}

type UpdateNotification struct {
	NodeID         int64  `json:"node_id"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
}
type UpdateModeResponse struct {
	Mode         UpdateMode `json:"mode"`
	AppliedNodes int        `json:"applied_nodes"`
	FailedNodes  int        `json:"failed_nodes"`
	Errors       []string   `json:"errors,omitempty"`
	Status       *UpdateInstallStatus `json:"status,omitempty"`
}

type UpdateInstallStatus struct {
	State string `json:"state"` // pending, confirmed, failed
	PreviousVersion string `json:"previous_version"`
	TargetVersion string `json:"target_version"`
	UpdatedAt time.Time `json:"updated_at"`
}
