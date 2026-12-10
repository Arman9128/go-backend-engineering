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
    return Response.json({ error: "Invalid project ID" }, { status: 400 });
  }
  return proxyGoAPI(request, `/projects/${id}/analytics`, "GET");
}
