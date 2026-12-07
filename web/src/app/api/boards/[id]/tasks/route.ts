import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;

  if (!/^[1-9]\d*$/.test(id)) {
    return Response.json({ error: "Invalid board ID" }, { status: 400 });
  }

  const query = new URL(request.url).searchParams.toString();
  const path = `/boards/${id}/tasks${query ? `?${query}` : ""}`;

  return proxyGoAPI(request, path, "GET");
}
