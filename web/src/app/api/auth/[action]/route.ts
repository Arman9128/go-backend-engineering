import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{
    action: string;
  }>;
};

const authEndpoints: Record<string, string> = {
  login: "/auth/login",
  register: "/auth/register",
  me: "/auth/me",
  logout: "/auth/logout",
};

async function handleAuthRequest(
  request: Request,
  context: RouteContext,
  method: "GET" | "POST",
): Promise<Response> {
  const { action } = await context.params;
  const path = authEndpoints[action];

  if (!path) {
    return Response.json(
      { error: "Not found" },
      { status: 404 },
    );
  }

  if (
    (action === "me" && method !== "GET") ||
    (action !== "me" && method !== "POST")
  ) {
    return Response.json(
      { error: "Method not allowed" },
      { status: 405 },
    );
  }

  return proxyGoAPI(request, path, method);
}

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  return handleAuthRequest(request, context, "GET");
}

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  return handleAuthRequest(request, context, "POST");
}
