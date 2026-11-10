import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/scheduler.dart';

import '../../app/theme/app_theme.dart';
import '../../app/theme/vm_tokens.dart';

// Push-to-talk hardware button and small glass widgets of the PTT screen,
// ported from the design reference (code.txt, sections 7 and 11). Every colour
// comes from the active theme's [VmTokens] (context.vm).

/// Prototype sizes: stage / core / icon.
class PttSizes {
  const PttSizes(this.stage, this.core, this.icon);

  static const phone = PttSizes(180, 116, 26);
  static const web = PttSizes(196, 128, 29);
  static const large = PttSizes(252, 160, 35);

  final double stage;
  final double core;
  final double icon;

  PttSizes scaled(double k) => PttSizes(stage * k, core * k, icon * k);
}

/// The tactile push-to-talk button: hairline ring, bloom, ripples, wave ring,
/// bezel → well → core with mic icon and label.
///
/// Purely visual: pointer press/release stays with the caller. [talking] is the
/// server-granted, published state — only then do ripples / wave ring run and
/// "● TALKING" + timer show. [waiting] (pressed, awaiting the grant) shows the
/// pressed core and a spinner, never TALKING.
class PttButton extends StatefulWidget {
  const PttButton({
    super.key,
    required this.talking,
    required this.waiting,
    required this.enabled,
    required this.idleLabel,
    this.sizes = PttSizes.web,
  });

  final bool talking;
  final bool waiting;
  final bool enabled;

  /// Label when not talking ("PUSH TO TALK", "MUTED", "CONNECTING"…).
  final String idleLabel;
  final PttSizes sizes;

  @override
  State<PttButton> createState() => _PttButtonState();
}

class _PttButtonState extends State<PttButton> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    final s = widget.sizes;
    final active = widget.talking;
    final pressed = active || widget.waiting;
    final hovered = _hover && widget.enabled && !pressed;
    final reduced = MediaQuery.disableAnimationsOf(context);
    final d = reduced ? Duration.zero : const Duration(milliseconds: 280);
    final a = vm.accentPrimary;

    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      cursor: widget.enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      child: SizedBox(
        width: s.stage,
        height: s.stage,
        child: Stack(
          alignment: Alignment.center,
          clipBehavior: Clip.none,
          children: [
            // Hairline ring.
            AnimatedScale(
              scale: active ? 1.03 : 1,
              duration: reduced ? Duration.zero : const Duration(milliseconds: 450),
              curve: const Cubic(0.22, 1, 0.36, 1),
              child: AnimatedContainer(
                key: const Key('pttHairline'),
                duration: d,
                width: s.stage,
                height: s.stage,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  border: Border.all(
                    color: active
                        ? a.withValues(alpha: 0.48)
                        : hovered
                        ? a.withValues(alpha: 0.28)
                        : vm.pttHairline,
                  ),
                ),
              ),
            ),
            // Bloom glow behind the bezel.
            IgnorePointer(
              child: AnimatedOpacity(
                opacity: active
                    ? 0.95
                    : hovered
                    ? 0.32
                    : 0,
                duration: d,
                child: AnimatedScale(
                  scale: active
                      ? 1.12
                      : hovered
                      ? 0.95
                      : 0.85,
                  duration: reduced ? Duration.zero : const Duration(milliseconds: 400),
                  child: ImageFiltered(
                    imageFilter: ui.ImageFilter.blur(sigmaX: 11, sigmaY: 11, tileMode: TileMode.decal),
                    child: Container(
                      width: s.core * 1.35,
                      height: s.core * 1.35,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        gradient: RadialGradient(
                          colors: [
                            a.withValues(alpha: 0.34),
                            vm.accentSecondary.withValues(alpha: 0.16),
                            vm.accentSecondary.withValues(alpha: 0),
                          ],
                          stops: const [0, 0.46, 0.72],
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
            if (active) _Ripples(size: s.stage * 0.92, reduced: reduced),
            if (active) WaveRing(key: const Key('waveRing'), size: s.core * 1.34, reduced: reduced),
            AnimatedScale(
              scale: pressed ? 0.945 : 1,
              duration: reduced ? Duration.zero : const Duration(milliseconds: 240),
              curve: const Cubic(0.22, 1, 0.36, 1),
              child: _Bezel(
                sizes: s,
                active: active,
                hovered: hovered,
                duration: d,
                child: _Core(
                  sizes: s,
                  active: active,
                  waiting: widget.waiting,
                  hovered: hovered,
                  enabled: widget.enabled,
                  idleLabel: widget.idleLabel,
                  duration: d,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _Bezel extends StatelessWidget {
  const _Bezel({
    required this.sizes,
    required this.active,
    required this.hovered,
    required this.duration,
    required this.child,
  });

  final PttSizes sizes;
  final bool active;
  final bool hovered;
  final Duration duration;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    return AnimatedContainer(
      duration: duration,
      width: sizes.core,
      height: sizes.core,
      padding: const EdgeInsets.all(7),
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        gradient: vm.pttBezel,
        boxShadow: [
          ...vm.pttBezelShadow,
          if (active) BoxShadow(color: vm.accentPrimary.withValues(alpha: 0.32), blurRadius: 36),
          if (hovered) BoxShadow(color: vm.accentPrimary.withValues(alpha: 0.18), blurRadius: 24),
        ],
      ),
      // Recessed well.
      child: Container(
        padding: const EdgeInsets.all(3),
        decoration: BoxDecoration(shape: BoxShape.circle, color: vm.pttWellBg),
        child: child,
      ),
    );
  }
}

class _Core extends StatelessWidget {
  const _Core({
    required this.sizes,
    required this.active,
    required this.waiting,
    required this.hovered,
    required this.enabled,
    required this.idleLabel,
    required this.duration,
  });

  final PttSizes sizes;
  final bool active;
  final bool waiting;
  final bool hovered;
  final bool enabled;
  final String idleLabel;
  final Duration duration;

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    final a = vm.accentPrimary;
    final iconColor = active
        ? a
        : enabled
        ? vm.pttMicIdle
        : vm.textMuted;
    return AnimatedContainer(
      key: const Key('pttCore'),
      duration: duration,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        border: Border.all(
          color: active
              ? a
              : hovered
              ? a.withValues(alpha: 0.42)
              : vm.pttCoreBorder,
        ),
        gradient: active
            ? vm.pttCoreActive
            : hovered
            ? vm.pttCoreHover
            : vm.pttCore,
        boxShadow: active ? vm.pttCoreActiveShadow : vm.pttCoreShadow,
      ),
      child: Opacity(
        opacity: enabled || active || waiting ? 1 : 0.55,
        // Scales down (never overflows) on small buttons and large text scales.
        child: Padding(
          padding: EdgeInsets.all(sizes.core * 0.1),
          child: Center(
            child: FittedBox(
              fit: BoxFit.scaleDown,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  AnimatedSlide(
                    offset: active ? const Offset(0, -0.07) : Offset.zero,
                    duration: duration,
                    child: AnimatedScale(
                      scale: active ? 1.04 : 1,
                      duration: duration,
                      child: Icon(
                        Icons.mic_none_rounded,
                        size: sizes.icon,
                        color: iconColor,
                        shadows: active ? [Shadow(color: a.withValues(alpha: 0.65), blurRadius: 10)] : null,
                      ),
                    ),
                  ),
                  const SizedBox(height: 6),
                  ConstrainedBox(
                    constraints: const BoxConstraints(minHeight: 24),
                    child: Center(
                      widthFactor: 1,
                      heightFactor: 1,
                      child: active
                          ? const _TalkingLabel()
                          : waiting
                          ? SizedBox.square(dimension: 12, child: CircularProgressIndicator(strokeWidth: 1.5, color: a))
                          : Text(
                              idleLabel,
                              style: TextStyle(
                                fontSize: 8,
                                fontWeight: FontWeight.w600,
                                letterSpacing: 1.6,
                                color: vm.textMuted,
                              ),
                            ),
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

/// "● TALKING" + mm:ss since the talk state began.
class _TalkingLabel extends StatefulWidget {
  const _TalkingLabel();

  @override
  State<_TalkingLabel> createState() => _TalkingLabelState();
}

class _TalkingLabelState extends State<_TalkingLabel> {
  final _start = DateTime.now();
  late final Timer _t = Timer.periodic(const Duration(milliseconds: 250), (_) => setState(() {}));

  @override
  void dispose() {
    _t.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    final s = DateTime.now().difference(_start).inSeconds;
    final mmss = '${(s ~/ 60).toString().padLeft(2, '0')}:${(s % 60).toString().padLeft(2, '0')}';
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            const _TalkingDot(),
            const SizedBox(width: 4),
            Text(
              'TALKING',
              style: TextStyle(fontSize: 8, fontWeight: FontWeight.w700, letterSpacing: 1.76, color: vm.accentPrimary),
            ),
          ],
        ),
        const SizedBox(height: 3),
        Text(
          mmss,
          key: const Key('pttTimer'),
          style: TextStyle(
            fontSize: 9.5,
            fontFeatures: const [FontFeature.tabularFigures()],
            fontWeight: FontWeight.w600,
            color: vm.textPrimary,
          ),
        ),
      ],
    );
  }
}

/// Pulsing 4 px dot (static under reduced motion).
class _TalkingDot extends StatefulWidget {
  const _TalkingDot();

  @override
  State<_TalkingDot> createState() => _TalkingDotState();
}

class _TalkingDotState extends State<_TalkingDot> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(seconds: 1));

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _syncMotion(_c, MediaQuery.disableAnimationsOf(context));
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final color = context.vm.accentPrimary;
    return AnimatedBuilder(
      animation: _c,
      builder: (_, _) {
        // 1 → 0.35 → 1 over one second.
        final k = _c.isAnimating ? 1 - 0.65 * math.sin(math.pi * _c.value) : 1.0;
        return Opacity(
          opacity: k,
          child: Transform.scale(
            scale: 0.7 + 0.3 * k,
            child: Container(
              width: 4,
              height: 4,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: color,
                boxShadow: [BoxShadow(color: color, blurRadius: 8)],
              ),
            ),
          ),
        );
      },
    );
  }
}

/// Three staggered acoustic ripples (2.1 s, 0.7 s apart) while talking.
/// Under reduced motion: one static ring.
class _Ripples extends StatefulWidget {
  const _Ripples({required this.size, required this.reduced});

  final double size;
  final bool reduced;

  @override
  State<_Ripples> createState() => _RipplesState();
}

class _RipplesState extends State<_Ripples> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 2100));

  static const _curve = Cubic(0.16, 0.84, 0.44, 1);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _syncMotion(_c, widget.reduced);
  }

  @override
  void didUpdateWidget(_Ripples old) {
    super.didUpdateWidget(old);
    _syncMotion(_c, widget.reduced);
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    final colors = [
      vm.accentPrimary.withValues(alpha: 0.56),
      vm.accentSecondary.withValues(alpha: 0.52),
      vm.accentPrimary.withValues(alpha: 0.4),
    ];
    Widget ring(Color c, double scale, double opacity) => Opacity(
      opacity: opacity.clamp(0, 1),
      child: Transform.scale(
        scale: scale,
        child: Container(
          width: widget.size,
          height: widget.size,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            border: Border.all(color: c, width: 1.5),
            boxShadow: [BoxShadow(color: vm.accentPrimary.withValues(alpha: 0.2), blurRadius: 22)],
          ),
        ),
      ),
    );
    if (widget.reduced) {
      return IgnorePointer(child: ring(colors[0], 1, 0.5));
    }
    return IgnorePointer(
      child: RepaintBoundary(
        child: AnimatedBuilder(
          animation: _c,
          builder: (_, _) => Stack(
            alignment: Alignment.center,
            clipBehavior: Clip.none,
            children: [
              for (var i = 0; i < 3; i++)
                Builder(
                  builder: (_) {
                    final t = (_c.value - i / 3) % 1.0;
                    final scale = 0.68 + 0.7 * _curve.transform(t);
                    // 0.82 → 0.24 at 65 % → 0.
                    final opacity = t < 0.65 ? 0.82 - (0.58 * t / 0.65) : 0.24 * (1 - (t - 0.65) / 0.35);
                    return ring(colors[i], scale, opacity);
                  },
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The animated wave ring around the core while talking (prototype JS §11):
/// a 64-point closed path, base radius 84 in a 200-unit box,
/// r = 84 + sin(5a+5.2t)·2.4 + cos(9a−7.8t)·1.5 + sin(3a+3.1t)·1.8,
/// stroked 1.8 with the accent → secondary gradient. Static under reduced motion.
class WaveRing extends StatefulWidget {
  const WaveRing({super.key, required this.size, required this.reduced});

  final double size;
  final bool reduced;

  @override
  State<WaveRing> createState() => _WaveRingState();
}

class _WaveRingState extends State<WaveRing> with SingleTickerProviderStateMixin {
  // The prototype advances phase by 0.032 per frame (≈ 1.92 per second at 60 Hz).
  static const _phasePerSecond = 1.92;
  final _phase = ValueNotifier<double>(0);
  late final Ticker _ticker = createTicker(
    (elapsed) => _phase.value = elapsed.inMicroseconds / Duration.microsecondsPerSecond * _phasePerSecond,
  );

  void _sync() {
    if (widget.reduced) {
      _ticker.stop();
      _phase.value = 0;
    } else if (!_ticker.isActive) {
      unawaited(_ticker.start());
    }
  }

  @override
  void initState() {
    super.initState();
    _sync();
  }

  @override
  void didUpdateWidget(WaveRing old) {
    super.didUpdateWidget(old);
    _sync();
  }

  @override
  void dispose() {
    _ticker.dispose();
    _phase.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    return IgnorePointer(
      child: TweenAnimationBuilder<double>(
        tween: Tween(begin: widget.reduced ? 1 : 0, end: 1),
        duration: widget.reduced ? Duration.zero : const Duration(milliseconds: 300),
        builder: (_, v, child) => Opacity(
          opacity: v,
          child: Transform.scale(scale: 0.94 + 0.06 * v, child: child),
        ),
        child: RepaintBoundary(
          child: CustomPaint(
            size: Size.square(widget.size),
            painter: _WavePainter(
              _phase,
              start: vm.accentPrimary.withValues(alpha: 0.92),
              end: vm.accentSecondary.withValues(alpha: 0.72),
            ),
          ),
        ),
      ),
    );
  }
}

class _WavePainter extends CustomPainter {
  _WavePainter(this.phase, {required this.start, required this.end}) : super(repaint: phase);

  final ValueListenable<double> phase;
  final Color start;
  final Color end;

  /// The prototype's path in its 200 × 200 view box.
  static Path wavePath(double phase) {
    final path = Path();
    for (var p = 0; p <= 64; p++) {
      final a = p / 64 * math.pi * 2;
      final r =
          84 +
          math.sin(a * 5 + phase * 5.2) * 2.4 +
          math.cos(a * 9 - phase * 7.8) * 1.5 +
          math.sin(a * 3 + phase * 3.1) * 1.8;
      final x = 100 + math.cos(a) * r;
      final y = 100 + math.sin(a) * r;
      p == 0 ? path.moveTo(x, y) : path.lineTo(x, y);
    }
    return path..close();
  }

  @override
  void paint(Canvas canvas, Size size) {
    final k = size.width / 200;
    canvas.scale(k);
    canvas.drawPath(
      wavePath(phase.value),
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.8
        ..strokeCap = StrokeCap.round
        ..shader = LinearGradient(colors: [start, end]).createShader(const Rect.fromLTWH(0, 0, 200, 200)),
    );
  }

  @override
  bool shouldRepaint(_WavePainter old) => old.start != start || old.end != end;
}

/// Starts or stops [c] for the reduced-motion setting. When stopped the value
/// is pinned to [pinned] (static frame).
void _syncMotion(AnimationController c, bool reduced, {bool reverse = false, double pinned = 1}) {
  if (reduced) {
    c
      ..stop()
      ..value = pinned;
  } else if (!c.isAnimating) {
    unawaited(c.repeat(reverse: reverse));
  }
}

/// Glass pill button (top-right "Log Out").
class GlassPill extends StatelessWidget {
  const GlassPill({super.key, required this.icon, required this.label, required this.onPressed});

  final IconData icon;
  final String label;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    return DecoratedBox(
      decoration: BoxDecoration(borderRadius: BorderRadius.circular(999), boxShadow: vm.pillShadow),
      child: OutlinedButton.icon(
        onPressed: onPressed,
        icon: Icon(icon, size: 16),
        label: Text(label),
        style: OutlinedButton.styleFrom(
          foregroundColor: vm.textSecondary,
          backgroundColor: vm.pillBg,
          side: BorderSide(color: vm.pillBorder),
          shape: const StadiumBorder(),
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          textStyle: const TextStyle(fontFamily: AppTheme.font, fontSize: 12.5, fontWeight: FontWeight.w500),
        ),
      ),
    );
  }
}

/// Small glass chip: dot + optional title + text, e.g. "● LIVE Connected".
class StatusChip extends StatelessWidget {
  const StatusChip({super.key, required this.text, required this.color, this.title});

  final String? title;
  final String text;
  final Color color;

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
      decoration: BoxDecoration(
        color: vm.pillBg,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: vm.pillBorder),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 7,
            height: 7,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: color,
              boxShadow: [BoxShadow(color: color, blurRadius: 8)],
            ),
          ),
          const SizedBox(width: 8),
          if (title != null) ...[
            Flexible(
              child: Text(
                title!,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: vm.textPrimary, fontSize: 11, fontWeight: FontWeight.w700, letterSpacing: 1.1),
              ),
            ),
            const SizedBox(width: 6),
          ],
          Flexible(
            child: Text(
              text,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: vm.textSecondary, fontSize: 11.5),
            ),
          ),
        ],
      ),
    );
  }
}

// ---- Host speaking -------------------------------------------------------------

/// Duration of one border pulse half-cycle: one full flash every 1.4 s
/// (≈ 0.7 flashes/s, well below the 3 flashes/s seizure threshold).
const hostPulseHalfCycle = Duration(milliseconds: 700);

/// Green outer screen border while the Host is speaking. Place it inside the
/// SafeArea; the stroke is inset by half its width so it is never clipped.
/// Animates only while mounted; static when the platform asks for reduced motion.
class HostSpeakingBorder extends StatefulWidget {
  const HostSpeakingBorder({super.key, this.strokeWidth = 4, this.radius = 22});

  final double strokeWidth;
  final double radius;

  @override
  State<HostSpeakingBorder> createState() => _HostSpeakingBorderState();
}

class _HostSpeakingBorderState extends State<HostSpeakingBorder> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: hostPulseHalfCycle, value: 1);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _syncMotion(_c, MediaQuery.disableAnimationsOf(context), reverse: true);
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return IgnorePointer(
      child: RepaintBoundary(
        child: CustomPaint(
          key: const Key('hostBorder'),
          size: Size.infinite,
          painter: _BorderPainter(_c, widget.strokeWidth, widget.radius, context.vm.hostSpeaking),
        ),
      ),
    );
  }
}

class _BorderPainter extends CustomPainter {
  _BorderPainter(this.t, this.stroke, this.radius, this.color) : super(repaint: t);

  final Animation<double> t;
  final double stroke;
  final double radius;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final v = Curves.easeInOut.transform(t.value);
    final r = RRect.fromRectAndRadius((Offset.zero & size).deflate(stroke / 2 + 1), Radius.circular(radius));
    // Soft inner glow, then the crisp stroke.
    canvas.drawRRect(
      r.deflate(stroke),
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = stroke * 2.5
        ..color = color.withValues(alpha: 0.10 + 0.18 * v)
        ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 8),
    );
    canvas.drawRRect(
      r,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = stroke
        ..color = color.withValues(alpha: 0.55 + 0.45 * v),
    );
  }

  @override
  bool shouldRepaint(_BorderPainter old) => old.stroke != stroke || old.radius != radius || old.color != color;
}

/// Small animated green waveform (five bars).
class HostWaveform extends StatefulWidget {
  const HostWaveform({super.key, this.width = 28, this.height = 16});

  final double width;
  final double height;

  @override
  State<HostWaveform> createState() => _HostWaveformState();
}

class _HostWaveformState extends State<HostWaveform> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 1100));
  bool _reduced = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _reduced = MediaQuery.disableAnimationsOf(context);
    _syncMotion(_c, _reduced);
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return RepaintBoundary(
      child: CustomPaint(
        key: const Key('hostWaveform'),
        size: Size(widget.width, widget.height),
        painter: _HostWavePainter(_c, animated: !_reduced, color: context.vm.hostSpeaking),
      ),
    );
  }
}

class _HostWavePainter extends CustomPainter {
  _HostWavePainter(this.t, {required this.animated, required this.color}) : super(repaint: t);

  final Animation<double> t;
  final bool animated;
  final Color color;

  static const _static = [0.45, 0.8, 1.0, 0.7, 0.4];

  @override
  void paint(Canvas canvas, Size size) {
    const n = 5;
    final gap = size.width / (n * 2 - 1);
    final paint = Paint()
      ..color = color
      ..strokeCap = StrokeCap.round
      ..strokeWidth = gap;
    for (var i = 0; i < n; i++) {
      final h = animated ? 0.3 + 0.7 * (0.5 + 0.5 * math.sin(2 * math.pi * t.value + i * 1.3)) : _static[i];
      final x = gap / 2 + i * gap * 2;
      final half = (size.height - gap) * h / 2;
      final cy = size.height / 2;
      canvas.drawLine(Offset(x, cy - half), Offset(x, cy + half), paint);
    }
  }

  @override
  bool shouldRepaint(_HostWavePainter old) => old.animated != animated || old.color != color;
}

/// "Host speaking" pill with the green waveform, announced as "Host is speaking".
/// When [active] is false a transparent, non-animated placeholder keeps the
/// same space so the PTT button never moves under the finger.
class HostSpeakingIndicator extends StatelessWidget {
  const HostSpeakingIndicator({super.key, required this.active});

  final bool active;

  @override
  Widget build(BuildContext context) {
    if (!active) {
      return const ExcludeSemantics(
        child: Opacity(opacity: 0, child: _HostPill(wave: SizedBox(width: 28, height: 16))),
      );
    }
    return Semantics(
      key: const Key('hostIndicator'),
      liveRegion: true,
      label: 'Host is speaking',
      excludeSemantics: true,
      child: const _HostPill(wave: HostWaveform()),
    );
  }
}

class _HostPill extends StatelessWidget {
  const _HostPill({required this.wave});

  final Widget wave;

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
      decoration: BoxDecoration(
        color: vm.pillBg,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: vm.hostSpeaking.withValues(alpha: 0.55)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          wave,
          const SizedBox(width: 8),
          Flexible(
            child: Text(
              'Host speaking',
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: vm.hostSpeaking, fontSize: 12, fontWeight: FontWeight.w600, letterSpacing: 0.4),
            ),
          ),
        ],
      ),
    );
  }
}
