import 'dart:math' as math;
import 'dart:ui';

import 'package:flutter/material.dart';

import '../../app/theme/app_theme.dart';
import '../../app/theme/vm_themes.dart';
import '../../app/theme/vm_tokens.dart';

// Legacy constants for widgets that are not theme-aware yet.
export '../../app/theme/vm_themes.dart' show Obsidian;

/// Below this width the prototype's compact "mobile" login sizes are used.
const _compactWidth = 600.0;

bool _isCompact(BuildContext context) => MediaQuery.sizeOf(context).width < _compactWidth;

/// Atmospheric backdrop of the active theme (code.txt section 5): login
/// gradient, two aurora glows + core glow, hairline mesh, dot grid, orbital
/// rings and a vignette. Static (the prototype's float/spin animations are
/// left out so the screen idles without repainting).
class ObsidianBackdrop extends StatelessWidget {
  const ObsidianBackdrop({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    return DecoratedBox(
      decoration: BoxDecoration(gradient: t.loginBg),
      child: Stack(
        fit: StackFit.expand,
        children: [
          IgnorePointer(
            child: CustomPaint(painter: _BackdropPainter(t, compact: _isCompact(context))),
          ),
          child,
        ],
      ),
    );
  }
}

class _BackdropPainter extends CustomPainter {
  const _BackdropPainter(this.t, {required this.compact});

  final VmTokens t;
  final bool compact;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final w = size.width;

    // Radial glow "radial-gradient(circle, c 0%, transparent 70%)" + CSS blur:
    // the blur is folded into a gradient that fades out to the full radius.
    void glow(Offset c, double r, Color color) {
      canvas.drawCircle(
        c,
        r,
        Paint()
          ..shader = RadialGradient(
            colors: [
              color,
              color.withValues(alpha: color.a * 0.45),
              color.withValues(alpha: 0),
            ],
            stops: const [0, 0.5, 1],
          ).createShader(Rect.fromCircle(center: c, radius: r)),
      );
    }

    // .bg-aurora-1: 66% wide, top -16%, left 4%; .bg-aurora-2: 68% wide,
    // bottom -18%, right 2%; .bg-aurora-core: 300 px centred.
    final a1 = w * 0.66, a2 = w * 0.68;
    glow(Offset(w * 0.04 + a1 / 2, -size.height * 0.16 + a1 / 2), a1 / 2, t.aurora1);
    glow(Offset(w - w * 0.02 - a2 / 2, size.height * 1.18 - a2 / 2), a2 / 2, t.aurora2);
    glow(center, 150, t.auroraCore);

    final maxR = math.sqrt(w * w + size.height * size.height) / 2; // farthest corner

    // .bg-hairline-mesh: 84 px grid, mask 0.72 @10% → 0 @78%.
    final mesh = Paint()..strokeWidth = 1;
    double meshMask(double d) => d <= 0.1 ? 0.72 : (d >= 0.78 ? 0 : 0.72 * (0.78 - d) / 0.68);
    for (double x = 0; x < w; x += 84) {
      for (double y = 0; y < size.height; y += 84) {
        final a = meshMask((Offset(x + 42, y + 42) - center).distance / maxR);
        if (a <= 0) continue;
        mesh.color = t.meshColor.withValues(alpha: t.meshColor.a * a);
        canvas
          ..drawLine(Offset(x, y), Offset(x, y + 84), mesh)
          ..drawLine(Offset(x, y), Offset(x + 84, y), mesh);
      }
    }

    // .bg-dot-grid: 1 px dots every 22 px, mask 0.85 @14% → 0.35 @56% → 0 @88%.
    double dotMask(double d) {
      if (d <= 0.14) return 0.85;
      if (d <= 0.56) return 0.85 - (d - 0.14) / 0.42 * 0.5;
      if (d <= 0.88) return 0.35 * (0.88 - d) / 0.32;
      return 0;
    }

    final dot = Paint();
    for (double y = 11; y < size.height; y += 22) {
      for (double x = 11; x < w; x += 22) {
        final a = dotMask((Offset(x, y) - center).distance / maxR);
        if (a <= 0) continue;
        dot.color = t.dotColor.withValues(alpha: t.dotColor.a * a);
        canvas.drawCircle(Offset(x, y), 1, dot);
      }
    }

    // .bg-orbital-svg: 500 px (310 px on mobile) at opacity 0.5.
    final s = (compact ? 310.0 : 500.0) / 500;
    Color half(Color c, [double o = 1]) => c.withValues(alpha: c.a * 0.5 * o);
    final stroke = Paint()..style = PaintingStyle.stroke;
    stroke
      ..color = half(t.orbital1)
      ..strokeWidth = 0.9;
    _dashedCircle(canvas, center, 185 * s, stroke);
    stroke
      ..color = half(t.orbital2)
      ..strokeWidth = 0.85;
    canvas.drawCircle(center, 230 * s, stroke);
    stroke
      ..color = half(t.glassBorder)
      ..strokeWidth = 0.8;
    canvas
      ..drawCircle(center, 140 * s, stroke)
      ..drawCircle(center + Offset(185 * s, 0), 2.5, Paint()..color = half(t.accentPrimary, 0.65))
      ..drawCircle(center - Offset(185 * s, 0), 2, Paint()..color = half(t.accentSecondary, 0.65));

    // .bg-vignette: transparent 44% → --t-vignette at the farthest corner.
    final rect = Offset.zero & size;
    canvas.drawRect(
      rect,
      Paint()
        ..shader = RadialGradient(
          radius: maxR / size.shortestSide,
          colors: [t.vignette.withValues(alpha: 0), t.vignette],
          stops: const [0.44, 1],
        ).createShader(rect),
    );
  }

  /// stroke-dasharray="4 8" (in the 500-unit viewBox).
  void _dashedCircle(Canvas canvas, Offset c, double r, Paint p) {
    final n = (2 * math.pi * r / 12).floor();
    for (var i = 0; i < n; i++) {
      canvas.drawArc(Rect.fromCircle(center: c, radius: r), i * 12 / r, 4 / r, false, p);
    }
  }

  @override
  bool shouldRepaint(covariant _BackdropPainter old) => old.t != t || old.compact != compact;
}

/// Machined glass card (code.txt section 6): 1 px gradient shell, frosted body
/// (backdrop blur 22), top specular rim. The CSS `inset` card highlight is
/// approximated by a 1 px top line.
class GlassCard extends StatelessWidget {
  const GlassCard({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    final compact = _isCompact(context);
    final width = MediaQuery.sizeOf(context).width;
    return Container(
      // .login-shell: width min(364px, 86%).
      constraints: BoxConstraints(maxWidth: math.min(364, width * 0.86)),
      padding: const EdgeInsets.all(1),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(22),
        gradient: t.cardShell,
        boxShadow: t.cardShadow,
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(21),
        child: BackdropFilter(
          filter: ImageFilter.blur(sigmaX: 11, sigmaY: 11), // CSS blur(22px) ≈ sigma 11
          child: Stack(
            children: [
              Container(
                decoration: BoxDecoration(
                  color: t.surfaceCard,
                  border: Border(top: BorderSide(color: t.cardInsetHighlight)),
                ),
                padding: compact
                    ? const EdgeInsets.fromLTRB(17, 19, 17, 18)
                    : const EdgeInsets.fromLTRB(24, 24, 24, 22),
                child: child,
              ),
              Positioned(
                top: 0,
                left: 0,
                right: 0,
                child: FractionallySizedBox(
                  widthFactor: 0.72, // left/right 14%
                  child: Opacity(
                    opacity: 0.9,
                    child: SizedBox(
                      height: 1,
                      child: DecoratedBox(decoration: BoxDecoration(gradient: t.specularRim)),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Title row: glowing accent dot + title, then a gradient divider.
class GlassHeading extends StatelessWidget {
  const GlassHeading(this.title, {super.key});

  final String title;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Container(
              width: 8,
              height: 8,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: t.accentPrimary,
                boxShadow: [BoxShadow(color: t.accentPrimary, blurRadius: 10)],
              ),
            ),
            const SizedBox(width: 9),
            Flexible(
              child: Text(
                title,
                style: TextStyle(
                  fontSize: _isCompact(context) ? 17 : 20,
                  fontWeight: FontWeight.w600,
                  letterSpacing: -0.4,
                  color: t.textPrimary,
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 10),
        SizedBox(
          height: 1,
          child: DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                colors: [
                  t.accentPrimary.withValues(alpha: 0.36),
                  t.accentSecondary.withValues(alpha: 0.14),
                  t.accentSecondary.withValues(alpha: 0),
                ],
              ),
            ),
          ),
        ),
      ],
    );
  }
}

/// Uppercase label above an inset input well with a leading icon.
class GlassField extends StatefulWidget {
  const GlassField({
    super.key,
    required this.label,
    required this.icon,
    required this.child,
    this.trailing,
    this.error = false,
  });

  final String label;
  final IconData icon;
  final Widget child;
  final Widget? trailing;

  /// Error state of the well (red border + ring, like `.input-well.is-error`).
  final bool error;

  @override
  State<GlassField> createState() => _GlassFieldState();
}

class _GlassFieldState extends State<GlassField> {
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    final compact = _isCompact(context);
    final error = widget.error;
    final borderColor = error ? t.error : (_focused ? t.accentPrimary : t.inputBorder);
    final iconColor = error ? t.error : (_focused ? t.accentPrimary : t.textMuted);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          widget.label.toUpperCase(),
          style: TextStyle(fontSize: 10, fontWeight: FontWeight.w600, letterSpacing: 1.4, color: t.textSecondary),
        ),
        const SizedBox(height: 6),
        Focus(
          onFocusChange: (f) => setState(() => _focused = f),
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 220),
            height: compact ? 38 : 42,
            decoration: BoxDecoration(
              color: _focused ? t.inputFocusBg : t.wellBg,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: borderColor),
              boxShadow: error
                  ? [BoxShadow(color: t.error.withValues(alpha: 0.18), spreadRadius: 3)]
                  : _focused
                  ? [
                      BoxShadow(color: t.accentPrimary.withValues(alpha: 0.16), spreadRadius: 3),
                      BoxShadow(color: t.accentSecondary.withValues(alpha: 0.14), blurRadius: 16),
                    ]
                  : null,
            ),
            // CSS inset shadow (inset 0 2px 6px) → top-edge shade inside the well.
            foregroundDecoration: BoxDecoration(
              borderRadius: BorderRadius.circular(12),
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: [t.insetShade, t.insetShade.withValues(alpha: 0)],
                stops: const [0, 0.22],
              ),
            ),
            padding: EdgeInsets.symmetric(horizontal: compact ? 10 : 12),
            child: Row(
              children: [
                Icon(widget.icon, size: 15, color: iconColor),
                SizedBox(width: compact ? 8 : 10),
                Expanded(child: widget.child),
                ?widget.trailing,
              ],
            ),
          ),
        ),
      ],
    );
  }
}

/// Text input styling inside a [GlassField]. The hint doubles as the
/// accessible name of the field. Pass the active [tokens] (`context.vm`);
/// without them Original Obsidian is used.
InputDecoration glassInputDecoration(String hint, {VmTokens? tokens}) {
  final t = tokens ?? VmTokens.obsidian;
  return InputDecoration(
    isCollapsed: true,
    filled: false,
    border: InputBorder.none,
    enabledBorder: InputBorder.none,
    focusedBorder: InputBorder.none,
    disabledBorder: InputBorder.none,
    errorBorder: InputBorder.none,
    focusedErrorBorder: InputBorder.none,
    hintText: hint,
    hintStyle: TextStyle(color: t.textMuted, fontSize: 13, fontWeight: FontWeight.w500),
  );
}

/// Text style of inputs inside a [GlassField] (colour: see [glassInputStyleOf]).
const glassInputStyle = TextStyle(fontSize: 13, fontWeight: FontWeight.w500, letterSpacing: 0.13);

/// [glassInputStyle] in the active theme's text colour.
TextStyle glassInputStyleOf(BuildContext context) => glassInputStyle.copyWith(color: context.vm.textPrimary);

/// Full-width gradient Login button (`.btn-login`).
class GlassButton extends StatelessWidget {
  const GlassButton({super.key, required this.label, required this.onPressed, this.busy = false});

  final String label;
  final VoidCallback? onPressed;
  final bool busy;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    final compact = _isCompact(context);
    final ink = t.onAccent;
    final enabled = onPressed != null;
    return Opacity(
      opacity: enabled || busy ? 1 : 0.6,
      child: DecoratedBox(
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: t.buttonBorder),
          gradient: t.accentButtonGradient,
          boxShadow: t.btnShadow,
        ),
        // CSS `inset 0 1px 0 rgba(255,255,255,.35)` → 1 px top highlight.
        child: DecoratedBox(
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            border: Border(top: BorderSide(color: t.buttonHighlight)),
          ),
          child: FilledButton(
            key: const Key('login'),
            onPressed: onPressed,
            style: FilledButton.styleFrom(
              minimumSize: Size.fromHeight(compact ? 38 : 42),
              backgroundColor: Colors.transparent,
              disabledBackgroundColor: Colors.transparent,
              shadowColor: Colors.transparent,
              foregroundColor: ink,
              disabledForegroundColor: ink,
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
              textStyle: TextStyle(
                fontFamily: AppTheme.font,
                fontSize: compact ? 12.5 : 13.5,
                fontWeight: FontWeight.w600,
                letterSpacing: 0.27,
              ),
            ),
            child: busy
                ? SizedBox.square(
                    dimension: 16,
                    child: CircularProgressIndicator(
                      strokeWidth: 2.5,
                      color: ink,
                      backgroundColor: ink.withValues(alpha: 0.28),
                    ),
                  )
                : Text(label),
          ),
        ),
      ),
    );
  }
}

/// Inline message in the active theme's palette.
class GlassNotice extends StatelessWidget {
  const GlassNotice(this.text, {super.key, this.error = true});

  final String text;
  final bool error;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    final color = error ? t.error : t.textSecondary;
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(error ? Icons.error_outline : Icons.info_outline, size: 16, color: color),
          const SizedBox(width: 8),
          Expanded(
            child: Text(text, style: TextStyle(color: color, fontSize: 12.5)),
          ),
        ],
      ),
    );
  }
}
