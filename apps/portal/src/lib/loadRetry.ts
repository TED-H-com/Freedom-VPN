import { ApiError, NetworkError } from '../api';

/**
 * Whether reading again could load what failed to load: the request got no
 * answer, the server failed or was busy, or the server said a retry may
 * work. A refusal or a missing resource answers the same way again.
 */
export function retryCanHelp(error: unknown): boolean {
  if (error instanceof NetworkError) {
    return true;
  }
  if (error instanceof ApiError) {
    return (
      error.retryable ||
      error.status >= 500 ||
      error.status === 408 ||
      error.status === 429
    );
  }
  // A failure that is not the server's answer may pass on a second read.
  return error != null;
}

/** The retry a failed load offers, or none when reading again cannot help. */
export function loadRetry(
  error: unknown,
  refetch: () => unknown,
): (() => void) | undefined {
  return retryCanHelp(error) ? () => void refetch() : undefined;
}
