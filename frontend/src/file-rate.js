// Count newly verified bytes only. Never carry a rate across a job change,
// rewind, reconnect or an extended gap between snapshots.
export function verifiedRate(previous, job, now) {
  if (!job?.id || job.link || !['RECEIVING', 'SENDING'].includes(job.state) ||
      !Number.isSafeInteger(job.verified) || job.verified < 0 || job.verified > job.bytes) return null;
  const sample = {id:job.id, peer:job.peer, bytes:job.verified, at:now, rate:0};
  if (previous?.id !== job.id || previous.peer !== job.peer) return sample;
  const elapsed = now - previous.at;
  if (elapsed > 0 && elapsed < 10000 && sample.bytes > previous.bytes)
    sample.rate = (sample.bytes - previous.bytes) * 1000 / elapsed;
  if (sample.rate > 0) sample.remaining = Math.ceil((job.bytes - job.verified) / sample.rate);
  return sample;
}
