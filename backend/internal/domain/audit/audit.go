// Package audit defines business audit events. Audit events are stored in
// PostgreSQL (append-only) and are separate from application logs.
//
// Metadata must never contain passwords, tokens, reset links or other secrets,
// and should reference entities by ID rather than copying personal data.
package audit

import "github.com/google/uuid"

// ActorType identifies who performed an action.
type ActorType string

const (
	ActorSuperAdmin ActorType = "SUPER_ADMIN"
	ActorAdmin      ActorType = "ADMIN"
	ActorUser       ActorType = "USER"
	ActorSystem     ActorType = "SYSTEM"
	ActorAnonymous  ActorType = "ANONYMOUS"
)

// Outcome of an audited action.
type Outcome string

const (
	Success Outcome = "SUCCESS"
	Failure Outcome = "FAILURE"
)

// Action names (lowercase dotted, validated by the database).
const (
	AdminLogin                = "admin.login"
	AdminLogout               = "admin.logout"
	AdminCreate               = "admin.create"
	AdminInvite               = "admin.invite"
	AdminInvitationAccept     = "admin.invitation.accept"
	AdminActivate             = "admin.activate"
	AdminDeactivate           = "admin.deactivate"
	AdminPasswordChange       = "admin.password.change"
	AdminPasswordResetRequest = "admin.password_reset.request"
	AdminPasswordResetConfirm = "admin.password_reset.confirm"
	AdminPasswordResetBySuper = "admin.password_reset.super_admin"
	AdminProfileUpdate        = "admin.profile.update"
	AdminUsernameChange       = "admin.username.change"
	AdminEmailChangeRequest   = "admin.email_change.request"
	AdminEmailChangeConfirm   = "admin.email_change.confirm"
	UserLogin                 = "user.login"
	UserLogout                = "user.logout"
	UserCreate                = "user.create"
	UserUpdate                = "user.update"
	UserDeactivate            = "user.deactivate"
	UserReactivate            = "user.reactivate"
	UserPasswordChange        = "user.password.change"
	UserPasswordReset         = "user.password_reset"
	UserPermanentDelete       = "user.permanent_delete"
	UserAccessLinkCreate      = "user.access_link.create"
	SessionReuseDetected      = "session.refresh_reuse_detected"
	RetentionPolicySet        = "retention.policy.set"

	// Meetings and Host controls (Phase 6).
	MeetingStart                = "meeting.start"
	MeetingEnd                  = "meeting.end"
	MeetingJoin                 = "meeting.join"
	MeetingLeave                = "meeting.leave"
	ParticipantMute             = "participant.mute"
	ParticipantUnmute           = "participant.unmute"
	MeetingMuteAll              = "meeting.mute_all"
	MeetingUnmuteAll            = "meeting.unmute_all"
	PTTUnauthorizedPublish      = "ptt.unauthorized_publish_revoked"
	LiveKitParticipantRemove    = "livekit.participant_removed"
	MeetingRoomsRecreate        = "meeting.livekit_rooms_recreated"
	RecordingStorageDeleteError = "recording.storage_delete.failed"
	RecordingDelete             = "recording.delete"
)

// Event is one audit record.
type Event struct {
	ActorType  ActorType
	ActorID    *uuid.UUID // admins.id for SUPER_ADMIN/ADMIN, users.id for USER
	TenantID   *uuid.UUID // owning Admin of the affected resource
	Action     string
	TargetType string
	TargetID   string
	Outcome    Outcome
	Metadata   map[string]any
}
