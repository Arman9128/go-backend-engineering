import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

// PUT moves the board into a project, or out of one with project_id null.
export async function PUT(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!/^[1-9]\d*$/.test(id)) {
    return Response.json({ error: "Invalid board ID" }, { status: 400 });
  }
  return proxyGoAPI(request, `/boards/${id}/project`, "PUT");
}
