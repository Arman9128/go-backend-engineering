import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ token: string }>;
};

// POST accepts an invitation: the Go API creates the account and sets the
// session cookie, which proxyGoAPI passes on.
export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { token } = await context.params;
  if (!/^[A-Za-z0-9_-]{20,100}$/.test(token)) {
    return Response.json({ error: "This invitation link is invalid" }, { status: 404 });
  }
  return proxyGoAPI(request, `/auth/invitations/${token}/accept`, "POST");
}
