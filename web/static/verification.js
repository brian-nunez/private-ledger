import { grouped } from './format.js';

function count(rows, singular, plural = singular + 's') {
  const n = rows?.length ?? 0;
  return grouped(n) + ' ' + (n === 1 ? singular : plural);
}

export function describeCheck(result) {
  if (typeof result.Healthy === 'boolean') {
    const errors = result.Errors ?? [];
    const warnings = result.Warnings ?? [];
    const passed = result.Healthy && !errors.length;
    return {
      title: !passed ? 'Integrity check failed' : warnings.length ? 'Integrity check passed with warnings' : 'Integrity check passed',
      summary: [count(result.ChecksRun, 'check'), count(errors, 'error'), count(warnings, 'warning')],
      groups: [['Errors', errors], ['Warnings', warnings]],
    };
  }
  if (typeof result.Clean !== 'boolean') throw new Error('Verification result unavailable.');
  const errors = result.BatchErrors ?? [];
  const changes = result.ExpectedDrift ?? [];
  const differences = result.Divergences ?? [];
  return {
    title: result.Clean && !errors.length && !differences.length ? 'Replay matched' : 'Replay needs review',
    summary: [
      grouped(result.BatchesReplayed) + (result.BatchesReplayed === 1 ? ' batch replayed' : ' batches replayed'),
      count(errors, 'batch error'), count(changes, 'expected change'), count(differences, 'unexplained difference'),
    ],
    groups: [['Batch errors', errors], ['Unexplained differences', differences], ['Expected changes', changes]],
  };
}

export function issueLabel(issue) {
  if (issue.BatchID) return 'Batch ' + issue.BatchID + ' could not be replayed';
  return [issue.EntityType ?? issue.Kind, issue.EntityID ?? issue.Key, issue.Field, issue.Code ?? issue.Reason]
    .filter(Boolean).map((value, index) => index === 1 ? value : value.replaceAll('_', ' ')).join(' · ');
}
