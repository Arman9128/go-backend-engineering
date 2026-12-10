import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; labelId: string }>;
};

const idPattern = /^[1-9]\d*$/;

async function labelPath(context: RouteContext): Promise<string | Response> {
  const { id, labelId } = await context.params;

  if (!idPattern.test(id)) {
    return Response.json({ error: "Invalid board ID" }, { status: 400 });
  }
  if (!idPattern.test(labelId)) {
    return Response.json({ error: "Invalid label ID" }, { status: 400 });
  }
  return `/boards/${id}/labels/${labelId}`;
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await labelPath(context);
  return typeof path === "string" ? proxyGoAPI(request, path, "PATCH") : path;
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await labelPath(context);
  return typeof path === "string" ? proxyGoAPI(request, path, "DELETE") : path;
}
