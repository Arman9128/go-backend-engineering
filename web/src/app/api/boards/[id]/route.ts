import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

async function boardPath(context: RouteContext): Promise<string | null> {
  const { id } = await context.params;
  return isID(id) ? `/boards/${id}` : null;
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await boardPath(context);
  if (!path) {
    return invalidID("board");
  }
  return proxyGoAPI(request, path, "PATCH");
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await boardPath(context);
  if (!path) {
    return invalidID("board");
  }
  return proxyGoAPI(request, path, "DELETE");
}
