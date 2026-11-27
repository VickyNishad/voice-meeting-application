import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../app/responsive/breakpoints.dart';
import '../../app/theme/app_theme.dart';
import '../../core/models/models.dart';
import '../auth/session_controller.dart';

class NavItem {
  const NavItem(this.path, this.label, this.icon, {this.selectedIcon, this.enabled = true, this.note});
  final String path;
  final String label;
  final IconData icon;
  final IconData? selectedIcon;
  final bool enabled;

  /// Shown for items that are not available yet.
  final String? note;
}

/// Navigation per role (docs/architecture/03-auth-and-authorization.md §4).
/// Recordings: Admins see their own; the Super Admin sees every tenant (backend-enforced).
List<NavItem> navFor(AdminAccount admin) => [
  if (admin.isSuperAdmin)
    const NavItem('/admins', 'Admins', Icons.admin_panel_settings_outlined, selectedIcon: Icons.admin_panel_settings),
  if (!admin.isSuperAdmin) const NavItem('/meetings', 'Meetings', Icons.groups_outlined, selectedIcon: Icons.groups),
  const NavItem('/users', 'Users', Icons.people_outline, selectedIcon: Icons.people),
  const NavItem('/recordings', 'Recordings', Icons.library_music_outlined, selectedIcon: Icons.library_music),
  const NavItem('/profile', 'My profile', Icons.person_outline, selectedIcon: Icons.person),
];

/// Signed-in layout: sidebar (full on desktop, compact on tablet, drawer on
/// mobile) and the page, both on the single [Brand.background] colour.
class AppShell extends ConsumerWidget {
  const AppShell({super.key, required this.location, required this.child});

  final String location;
  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final admin = ref.watch(sessionProvider.select((s) => s.admin));
    if (admin == null) return const Scaffold(body: Center(child: CircularProgressIndicator()));
    final items = navFor(admin);
    var selected = -1;
    for (var i = 0; i < items.length; i++) {
      if (location.startsWith(items[i].path)) selected = i;
    }
    final size = Breakpoints.ofContext(context);
    void signOut() => ref.read(sessionProvider.notifier).logout();

    if (size == ScreenSize.mobile) {
      return Scaffold(
        appBar: AppBar(
          title: const _BrandMark(dark: false),
          actions: [
            IconButton(
              key: const Key('sign-out'),
              tooltip: 'Sign out',
              icon: const Icon(Icons.logout),
              onPressed: signOut,
            ),
          ],
        ),
        drawer: Drawer(
          child: _Sidebar(
            items: items,
            selected: selected,
            admin: admin,
            compact: false,
            showSignOut: false,
            onSelect: (i) {
              Navigator.pop(context);
              context.go(items[i].path);
            },
            onSignOut: signOut,
          ),
        ),
        body: child,
      );
    }
    return Scaffold(
      body: Row(
        children: [
          _Sidebar(
            items: items,
            selected: selected,
            admin: admin,
            compact: size == ScreenSize.tablet,
            onSelect: (i) => context.go(items[i].path),
            onSignOut: signOut,
          ),
          Expanded(child: child),
        ],
      ),
    );
  }
}

class _Sidebar extends StatelessWidget {
  const _Sidebar({
    required this.items,
    required this.selected,
    required this.admin,
    required this.compact,
    required this.onSelect,
    required this.onSignOut,
    this.showSignOut = true,
  });

  final List<NavItem> items;
  final int selected;
  final AdminAccount admin;
  final bool compact;
  final ValueChanged<int> onSelect;
  final VoidCallback onSignOut;
  final bool showSignOut;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: compact ? 92 : 256,
      // Same solid colour as the page; a hairline separates the two.
      decoration: const BoxDecoration(
        color: Brand.background,
        border: Border(right: BorderSide(color: Brand.navyBorder)),
      ),
      child: SafeArea(
        right: false,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: EdgeInsets.fromLTRB(compact ? 0 : 20, 22, compact ? 0 : 20, 18),
              child: compact ? const Center(child: _LogoTile()) : const _BrandMark(dark: true),
            ),
            if (!compact)
              const Padding(
                padding: EdgeInsets.fromLTRB(24, 6, 24, 8),
                child: Text(
                  'MENU',
                  style: TextStyle(
                    color: Color(0xFF64748B),
                    fontSize: 11,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 1.4,
                  ),
                ),
              ),
            Expanded(
              child: ListView(
                padding: EdgeInsets.symmetric(horizontal: compact ? 10 : 12),
                children: [
                  for (var i = 0; i < items.length; i++)
                    _NavTile(item: items[i], selected: i == selected, compact: compact, onTap: () => onSelect(i)),
                ],
              ),
            ),
            const Divider(color: Color(0x1FFFFFFF), height: 1),
            _UserCard(admin: admin, compact: compact, showSignOut: showSignOut, onSignOut: onSignOut),
          ],
        ),
      ),
    );
  }
}

class _NavTile extends StatelessWidget {
  const _NavTile({required this.item, required this.selected, required this.compact, required this.onTap});

  final NavItem item;
  final bool selected;
  final bool compact;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final enabled = item.enabled;
    final fg = selected
        ? Colors.white
        : enabled
        ? Brand.chromeText
        : const Color(0xFF6B72A8);
    final icon = Icon(
      selected ? (item.selectedIcon ?? item.icon) : item.icon,
      size: 22,
      color: selected ? const Color(0xFF67E8F9) : fg,
    );
    final label = Text(
      item.label,
      overflow: TextOverflow.ellipsis,
      style: TextStyle(
        color: fg,
        fontSize: compact ? 11 : 14,
        fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
      ),
    );
    final body = compact
        ? Padding(
            padding: const EdgeInsets.symmetric(vertical: 10),
            child: Column(mainAxisSize: MainAxisSize.min, children: [icon, const SizedBox(height: 4), label]),
          )
        : Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
            child: Row(
              children: [
                icon,
                const SizedBox(width: 12),
                Expanded(child: label),
                if (!enabled)
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                    decoration: BoxDecoration(
                      color: const Color(0x14FFFFFF),
                      borderRadius: BorderRadius.circular(20),
                      border: Border.all(color: const Color(0x1FFFFFFF)),
                    ),
                    child: const Text(
                      'Soon',
                      style: TextStyle(color: Brand.chromeTextDim, fontSize: 10.5, fontWeight: FontWeight.w600),
                    ),
                  ),
              ],
            ),
          );
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Tooltip(
        message: item.note ?? (compact ? item.label : ''),
        child: Semantics(
          selected: selected,
          enabled: enabled,
          button: true,
          child: Material(
            color: selected ? const Color(0x26FFFFFF) : Colors.transparent,
            borderRadius: BorderRadius.circular(10),
            child: InkWell(
              borderRadius: BorderRadius.circular(10),
              hoverColor: const Color(0x12FFFFFF),
              onTap: enabled ? onTap : null,
              child: Stack(
                children: [
                  body,
                  if (selected && !compact)
                    Positioned(
                      left: 0,
                      top: 10,
                      bottom: 10,
                      child: Container(
                        width: 3,
                        decoration: BoxDecoration(gradient: Brand.markGradient, borderRadius: BorderRadius.circular(3)),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _UserCard extends StatelessWidget {
  const _UserCard({required this.admin, required this.compact, required this.showSignOut, required this.onSignOut});

  final AdminAccount admin;
  final bool compact;
  final bool showSignOut;
  final VoidCallback onSignOut;

  @override
  Widget build(BuildContext context) {
    final role = admin.isSuperAdmin ? 'Super Admin' : 'Admin';
    final avatar = CircleAvatar(
      radius: 18,
      backgroundColor: Brand.cyanDeep,
      child: Text(
        _initials(admin.displayName),
        style: const TextStyle(color: Colors.white, fontSize: 13, fontWeight: FontWeight.w700),
      ),
    );
    final signOut = IconButton(
      key: const Key('sign-out'),
      tooltip: 'Sign out',
      icon: const Icon(Icons.logout, size: 20, color: Brand.chromeText),
      onPressed: onSignOut,
    );
    if (compact) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 14),
        child: Column(
          children: [
            Tooltip(message: '${admin.displayName} · $role', child: avatar),
            if (showSignOut) ...[const SizedBox(height: 6), signOut],
          ],
        ),
      );
    }
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 14, 8, 14),
      child: Row(
        children: [
          avatar,
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  admin.displayName,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(color: Brand.navyTextStrong, fontSize: 13.5, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 2),
                Text(role, style: const TextStyle(color: Brand.chromeText, fontSize: 12)),
              ],
            ),
          ),
          if (showSignOut) signOut,
        ],
      ),
    );
  }

  static String _initials(String name) {
    final parts = name.trim().split(RegExp(r'\s+')).where((p) => p.isNotEmpty).toList();
    if (parts.isEmpty) return '?';
    final first = parts.first.characters.first;
    final last = parts.length > 1 ? parts.last.characters.first : '';
    return (first + last).toUpperCase();
  }
}

/// Gradient logo tile.
class _LogoTile extends StatelessWidget {
  const _LogoTile({this.size = 38});
  final double size;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        gradient: Brand.markGradient,
        borderRadius: BorderRadius.circular(size * 0.28),
        boxShadow: const [BoxShadow(color: Color(0x554F46E5), blurRadius: 14, offset: Offset(0, 4))],
      ),
      child: Icon(Icons.graphic_eq_rounded, color: Colors.white, size: size * 0.58),
    );
  }
}

/// Logo tile + product name.
class _BrandMark extends StatelessWidget {
  const _BrandMark({required this.dark});
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        _LogoTile(size: dark ? 38 : 32),
        const SizedBox(width: 12),
        Flexible(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                'VoiceMeeting',
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: dark ? Colors.white : scheme.onSurface,
                  fontSize: 16,
                  fontWeight: FontWeight.w700,
                  letterSpacing: -0.2,
                ),
              ),
              Text(
                'Admin console',
                style: TextStyle(color: dark ? Brand.chromeText : scheme.onSurfaceVariant, fontSize: 11.5),
              ),
            ],
          ),
        ),
      ],
    );
  }
}
