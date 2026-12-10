import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

const positiveID = /^[1-9]\d*$/;

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!positiveID.test(id)) {
    return Response.json({ error: "Invalid task ID" }, { status: 400 });
  }

  const search = new URL(request.url).search;
  return proxyGoAPI(request, `/tasks/${id}/comments${search}`, "GET");
}

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!positiveID.test(id)) {
    return Response.json({ error: "Invalid task ID" }, { status: 400 });
  }

  return proxyGoAPI(request, `/tasks/${id}/comments`, "POST");
}
