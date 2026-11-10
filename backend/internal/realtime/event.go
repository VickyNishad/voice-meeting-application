// Package realtime delivers meeting lifecycle events to User apps over an
// authenticated Server-Sent Events stream.
//
//   - TicketStore issues short-lived, single-use stream tickets (EventSource
//     cannot send an Authorization header).
//   - Broker publishes events on Redis Pub/Sub so every backend instance sees
//     them, and fans them out to its local Hub subscribers of the same tenant.
//   - Serve writes the event stream for one subscriber.
//
// Delivery is best effort: GET /meetings/current stays the source of truth.
package realtime

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// Event types and the meeting status they carry.
const (
	TypeMeetingStarted = "meeting.started"
	TypeMeetingEnded   = "meeting.ended"

	StatusLive  = "LIVE"
	StatusEnded = "ENDED"
)

// Event is a meeting lifecycle change for one tenant (the owning Admin).
type Event struct {
	Type      string    `json:"type"`
	MeetingID uuid.UUID `json:"meetingId"`
	Status    string    `json:"status"`
	// AdminID routes the event; it is never sent to clients.
	AdminID uuid.UUID `json:"adminId"`
}

// Started builds a meeting.started event.
func Started(adminID, meetingID uuid.UUID) Event {
	return Event{Type: TypeMeetingStarted, MeetingID: meetingID, Status: StatusLive, AdminID: adminID}
}

// Ended builds a meeting.ended event.
func Ended(adminID, meetingID uuid.UUID) Event {
	return Event{Type: TypeMeetingEnded, MeetingID: meetingID, Status: StatusEnded, AdminID: adminID}
}

func (e Event) valid() bool {
	switch {
	case e.AdminID == uuid.Nil, e.MeetingID == uuid.Nil:
		return false
	case e.Type == TypeMeetingStarted:
		return e.Status == StatusLive
	case e.Type == TypeMeetingEnded:
		return e.Status == StatusEnded
	}
	return false
}

// wireData is the SSE data payload (no tenant id).
type wireData struct {
	Type      string    `json:"type"`
	MeetingID uuid.UUID `json:"meetingId"`
	Status    string    `json:"status"`
}

// SSE renders the event as one Server-Sent Events frame:
//
//	event: meeting
//	id: <meetingId>:<status>
//	data: {"type":"meeting.started","meetingId":"<uuid>","status":"LIVE"}
func (e Event) SSE() []byte {
	data, _ := json.Marshal(wireData{Type: e.Type, MeetingID: e.MeetingID, Status: e.Status})
	return fmt.Appendf(nil, "event: meeting\nid: %s:%s\ndata: %s\n\n", e.MeetingID, e.Status, data)
}
