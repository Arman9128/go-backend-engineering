/**
 * readError returns the API's error message from a failed response, or the
 * fallback with the HTTP status when the body has none.
 */
export async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}
