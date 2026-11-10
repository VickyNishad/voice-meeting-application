import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../core/models/models.dart';
import '../../shared/widgets.dart';

/// Explains the retention gate (ADR-0001 §7): meetings cannot start without an
/// ACTIVE policy whose value is within the configured limits.
class RetentionStatusBanner extends StatelessWidget {
  const RetentionStatusBanner({super.key, required this.status, this.forSelf = true, this.action});

  final RetentionStatus status;
  final bool forSelf;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final who = forSelf ? 'You' : 'This Admin';
    if (!status.configured) {
      return NoticeBanner(
        key: const Key('retention-missing'),
        warning: true,
        title: 'Recording retention policy required',
        message:
            '$who cannot start meetings until a recording retention policy is configured. '
            'The policy decides how long meeting recordings are kept.',
        action: action,
      );
    }
    if (!status.valid) {
      return NoticeBanner(
        key: const Key('retention-invalid'),
        warning: true,
        title: 'Retention policy outside the allowed limits',
        message:
            '$who cannot start meetings until the policy is updated'
            '${status.violation == null ? '' : ': ${status.violation}'}.',
        action: action,
      );
    }
    return NoticeBanner(
      key: const Key('retention-ok'),
      title: 'Retention policy active',
      message:
          'Recordings of meetings started from now on are kept for ${status.policy!.retentionDays} days. '
          'Recordings already made keep the expiry set when their meeting started.',
      action: action,
    );
  }
}

/// Edits a retention policy. [requireReason] is set when a Super Admin changes
/// another Admin's policy (reason is mandatory and audited; the Admin is notified).
class RetentionEditor extends StatefulWidget {
  const RetentionEditor({super.key, required this.status, required this.onSave, this.requireReason = false});

  final RetentionStatus status;
  final bool requireReason;
  final Future<RetentionStatus> Function(int days, String reason) onSave;

  @override
  State<RetentionEditor> createState() => _RetentionEditorState();
}

class _RetentionEditorState extends State<RetentionEditor> {
  final _form = GlobalKey<FormState>();
  late final TextEditingController _days = TextEditingController(
    text: widget.status.policy?.retentionDays.toString() ?? '',
  );
  final _reason = TextEditingController();
  bool _busy = false;
  Object? _error;

  @override
  void dispose() {
    _days.dispose();
    _reason.dispose();
    super.dispose();
  }

  String get _limitsText {
    final min = widget.status.minDays;
    final max = widget.status.maxDays;
    if (min == null && max == null) return 'No platform limits are configured.';
    return 'Allowed: ${min ?? 1}–${max ?? '∞'} days.';
  }

  Future<void> _save() async {
    if (!_form.currentState!.validate()) return;
    final days = int.parse(_days.text);
    final ok = await confirm(
      context,
      title: 'Save retention policy?',
      message:
          'Meetings started from now on will keep recordings for $days days. '
          'Existing recordings keep their current expiry.',
      confirmLabel: 'Save',
    );
    if (!ok) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await widget.onSave(days, _reason.text.trim());
      _reason.clear();
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final min = widget.status.minDays ?? 1;
    final max = widget.status.maxDays;
    return Form(
      key: _form,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
          SizedBox(
            width: 280,
            child: TextFormField(
              key: const Key('retention-days'),
              controller: _days,
              keyboardType: TextInputType.number,
              inputFormatters: [FilteringTextInputFormatter.digitsOnly],
              decoration: InputDecoration(
                labelText: 'Retention (days)',
                helperText: _limitsText,
                errorText: fieldError(_error, 'retentionDays'),
              ),
              validator: (v) {
                final n = int.tryParse(v ?? '');
                if (n == null) return 'Enter a number of days';
                if (n < min) return 'Must be at least $min';
                if (max != null && n > max) return 'Must be at most $max';
                return null;
              },
            ),
          ),
          if (widget.requireReason) ...[
            const SizedBox(height: 12),
            TextFormField(
              key: const Key('retention-reason'),
              controller: _reason,
              maxLines: 2,
              decoration: InputDecoration(
                labelText: 'Reason for the change',
                helperText: 'Required. Recorded in the audit log.',
                errorText: fieldError(_error, 'reason'),
              ),
              validator: (v) => (v == null || v.trim().isEmpty) ? 'A reason is required' : null,
            ),
          ],
          const SizedBox(height: 16),
          FilledButton(
            key: const Key('retention-save'),
            onPressed: _busy ? null : _save,
            child: const Text('Save policy'),
          ),
        ],
      ),
    );
  }
}
