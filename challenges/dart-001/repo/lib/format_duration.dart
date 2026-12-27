/// Format a clip length in seconds.
///
/// Below one hour, return m:ss, with seconds padded to two digits.
/// From one hour, return h:mm:ss, with minutes and seconds padded to two
/// digits. Hours keep counting beyond 24; there is no days component.
/// Negative input is treated as zero.
String formatDuration(int seconds) {
  if (seconds < 0) {
    seconds = 0;
  }

  final hours = seconds ~/ 3600;
  final minutes = seconds ~/ 60;
  final remainder = seconds % 60;

  if (hours == 0) {
    final paddedSeconds = remainder.toString().padLeft(2, '0');
    return '$minutes:$paddedSeconds';
  }

  return '$hours:$minutes:$remainder';
}
