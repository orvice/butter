String formatBytes(int bytes) {
  const kib = 1024, mib = 1024 * kib, gib = 1024 * mib;
  if (bytes < kib) return '$bytes B';
  if (bytes < mib) return '${(bytes / kib).toStringAsFixed(1)} KiB';
  if (bytes < gib) return '${(bytes / mib).toStringAsFixed(1)} MiB';
  return '${(bytes / gib).toStringAsFixed(1)} GiB';
}
