package service

import (
	"context"
	"errors"

	"voicemeetingplatform/backend/internal/livekit"
)

// LiveKitPTTPermissions implements PTTPermissions with RoomService.UpdateParticipant.
type LiveKitPTTPermissions struct{ Rooms livekit.RoomAPI }

// GrantPublish grants microphone publishing. A participant that is not in the
// TALK room cannot be granted (the start fails with PTT_GRANT_FAILED).
func (p LiveKitPTTPermissions) GrantPublish(ctx context.Context, room, identity string) error {
	return p.Rooms.SetPublish(ctx, room, identity, true)
}

// RevokePublish revokes publishing; a participant no longer in the room holds
// no permission, so that counts as revoked.
func (p LiveKitPTTPermissions) RevokePublish(ctx context.Context, room, identity string) error {
	if err := p.Rooms.SetPublish(ctx, room, identity, false); err != nil && !errors.Is(err, livekit.ErrNotFound) {
		return err
	}
	return nil
}
