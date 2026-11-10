import '../meetings_repository.dart';

/// What the Host sees for one User. Derived only from real state:
/// - [speaking]: the User's audio is arriving in the TALK room (LiveKit
///   subscription, which exists only under a server-granted PTT lease) — never
///   from a local button.
/// - [mutedByHost]: the participant's `muted` flag from the API.
/// - [mutedByAll]: the meeting's global mute.
/// Users have no self-mute (press-and-hold only): not speaking = listening.
/// Disconnected Users are not in the participant list at all.
enum ParticipantStatus { speaking, mutedByHost, mutedByAll, listening }

ParticipantStatus statusOf(Participant p, {required Set<String> talking, required bool globalMute}) {
  if (talking.contains(p.identity)) return ParticipantStatus.speaking;
  if (p.muted) return ParticipantStatus.mutedByHost;
  if (globalMute) return ParticipantStatus.mutedByAll;
  return ParticipantStatus.listening;
}

extension ParticipantStatusText on ParticipantStatus {
  String get label => switch (this) {
    ParticipantStatus.speaking => 'Speaking',
    ParticipantStatus.mutedByHost => 'Muted by host',
    ParticipantStatus.mutedByAll => 'Everyone muted',
    ParticipantStatus.listening => 'Listening',
  };

  bool get muted => this == ParticipantStatus.mutedByHost || this == ParticipantStatus.mutedByAll;
}

/// Gallery filter.
enum ParticipantFilter { all, speaking, muted }

/// Case-insensitive match on display name or User ID.
bool matchesQuery(Participant p, String query) {
  final q = query.trim().toLowerCase();
  if (q.isEmpty) return true;
  return p.displayName.toLowerCase().contains(q) || p.publicUserId.toLowerCase().contains(q);
}

/// Filters by [query] and [filter]. Speaking Users are listed first, then in
/// join order, so active speakers are visible without paging.
List<Participant> visibleParticipants(
  List<Participant> all, {
  required Set<String> talking,
  required bool globalMute,
  String query = '',
  ParticipantFilter filter = ParticipantFilter.all,
}) {
  final out = <Participant>[];
  for (final p in all) {
    if (!matchesQuery(p, query)) continue;
    final s = statusOf(p, talking: talking, globalMute: globalMute);
    if (filter == ParticipantFilter.speaking && s != ParticipantStatus.speaking) continue;
    if (filter == ParticipantFilter.muted && !s.muted) continue;
    out.add(p);
  }
  // Stable: speaking first, otherwise keep the API's join order.
  final speaking = [
    for (final p in out)
      if (talking.contains(p.identity)) p,
  ];
  if (speaking.isEmpty) return out;
  return [
    ...speaking,
    for (final p in out)
      if (!talking.contains(p.identity)) p,
  ];
}

/// One page of the gallery.
class GalleryPage {
  const GalleryPage({
    required this.items,
    required this.page,
    required this.pageCount,
    required this.start,
    required this.total,
  });

  final List<Participant> items;

  /// Zero-based page index (clamped).
  final int page;
  final int pageCount;

  /// Zero-based index of the first item on this page.
  final int start;
  final int total;

  /// "1–30 of 300" (empty list: "0 of 0").
  String get rangeLabel => total == 0 ? '0 of 0' : '${start + 1}–${start + items.length} of $total';
}

GalleryPage pageOf(List<Participant> items, {required int page, required int pageSize}) {
  final pageCount = items.isEmpty ? 1 : (items.length / pageSize).ceil();
  final p = page.clamp(0, pageCount - 1);
  final start = p * pageSize;
  final end = (start + pageSize).clamp(0, items.length);
  return GalleryPage(
    items: items.sublist(start, end),
    page: p,
    pageCount: pageCount,
    start: start,
    total: items.length,
  );
}

/// Initials for an avatar ("Ana Maria Lopez" → "AL").
String initialsOf(String name) {
  final parts = name.trim().split(RegExp(r'\s+')).where((s) => s.isNotEmpty).toList();
  if (parts.isEmpty) return '?';
  if (parts.length == 1) return parts.first.characters.take(2).toUpperCase();
  return (parts.first.characters.first + parts.last.characters.first).toUpperCase();
}

extension on String {
  _Chars get characters => _Chars(this);
}

class _Chars {
  _Chars(this.s);
  final String s;
  List<String> get _runes => s.runes.map(String.fromCharCode).toList();
  String get first => _runes.first;
  String take(int n) => _runes.take(n).join();
}
