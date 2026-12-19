// Include the waiting time between checkpoints. A repeated snapshot cannot
// earn throughput and a rewind or suspended job starts a new estimate.
export function verifiedRate(previous, job, now) {
  if (!job?.id || job.link || !['RECEIVING', 'SENDING'].includes(job.state) ||
      !Number.isSafeInteger(job.verified) || job.verified < 0 || job.verified > job.bytes) return null;
  const sample = {id:job.id, peer:job.peer, bytes:job.verified, at:now, rate:0};
  if (previous?.id !== job.id || previous.peer !== job.peer) return sample;
  const elapsed = now - previous.at;
  if (elapsed <= 0 || elapsed >= 10000 || sample.bytes < previous.bytes) return sample;
  if (sample.bytes === previous.bytes) {
    sample.at = previous.at;
    sample.average = previous.average;
    return sample;
  }
  const measured = (sample.bytes - previous.bytes) * 1000 / elapsed;
  sample.average = previous.average ? previous.average * 0.6 + measured * 0.4 : measured;
  sample.rate = sample.average;
  sample.remaining = Math.ceil((job.bytes - sample.bytes) / sample.rate);
  return sample;
}
