// Headers passed on to the Go API. x-forwarded-for carries the client
// address for rate limiting: Next.js sets it from the socket when the
// client did not send one, and the Go API trusts it only from addresses in
// TRUSTED_PROXIES.
const forwardedHeaders = [
  "cookie",
  "origin",
  "content-type",
  "accept",
  "x-forwarded-for",
];

type GoAPIOptions = {
  method?: string;
  headers?: HeadersInit;
  body?: BodyInit | null;
};

export async function goAPI(
  path: string,
  options: GoAPIOptions = {},
): Promise<Response> {
  const baseURL = process.env.GO_API_URL;

  if (!baseURL) {
    return Response.json(
      { error: "Backend API is not configured" },
      { status: 500 },
    );
  }

  const incomingHeaders = new Headers(options.headers);
  const headers = new Headers();

  for (const name of forwardedHeaders) {
    const value = incomingHeaders.get(name);

    if (value) {
      headers.set(name, value);
    }
  }

  try {
    return await fetch(
      `${baseURL.replace(/\/+$/, "")}/${path.replace(/^\/+/, "")}`,
      {
        method: options.method ?? "GET",
        headers,
        body: options.body,
        cache: "no-store",
        redirect: "manual",
      },
    );
  } catch {
    return Response.json(
      { error: "Backend API is unavailable" },
      { status: 502 },
    );
  }
}

const idPattern = /^[1-9]\d*$/;

// isID reports whether a path or query value is a positive integer ID.
export function isID(value: string): boolean {
  return idPattern.test(value);
}

// invalidID is the 400 response for a malformed ID, such as "board".
export function invalidID(what: string): Response {
  return Response.json({ error: `Invalid ${what} ID` }, { status: 400 });
}

export async function proxyGoAPI(
  request: Request,
  path: string,
  method: string = request.method,
): Promise<Response> {
  const headers = new Headers();

  for (const name of forwardedHeaders) {
    const value = request.headers.get(name);

    if (value) {
      headers.set(name, value);
    }
  }

  const body =
    method === "GET" || method === "HEAD"
      ? undefined
      : await request.text();

  const upstream = await goAPI(path, {
    method,
    headers,
    body,
  });

  const responseHeaders = new Headers();
  const contentType = upstream.headers.get("content-type");

  if (contentType) {
    responseHeaders.set("content-type", contentType);
  }

  const upstreamHeaders = upstream.headers as Headers & {
    getSetCookie?: () => string[];
  };

  const setCookies = upstreamHeaders.getSetCookie?.() ?? [];
  const fallbackCookie = upstream.headers.get("set-cookie");

  for (const cookie of setCookies) {
    responseHeaders.append("set-cookie", cookie);
  }

  if (setCookies.length === 0 && fallbackCookie) {
    responseHeaders.append("set-cookie", fallbackCookie);
  }

  return new Response(
    upstream.status === 204 || method === "HEAD" ? null : upstream.body,
    {
      status: upstream.status,
      headers: responseHeaders,
    },
  );
}
