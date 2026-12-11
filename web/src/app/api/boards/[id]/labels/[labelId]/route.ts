import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; labelId: string }>;
};


async function labelPath(context: RouteContext): Promise<string | Response> {
  const { id, labelId } = await context.params;

  if (!isID(id)) {
    return invalidID("board");
  }
  if (!isID(labelId)) {
    return invalidID("label");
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
