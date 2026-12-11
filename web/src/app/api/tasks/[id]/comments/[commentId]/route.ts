import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; commentId: string }>;
};

async function commentPath(context: RouteContext): Promise<string | null> {
  const { id, commentId } = await context.params;
  if (!isID(id) || !isID(commentId)) {
    return null;
  }
  return `/tasks/${id}/comments/${commentId}`;
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await commentPath(context);
  if (!path) {
    return invalidID("comment");
  }
  return proxyGoAPI(request, path, "PATCH");
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await commentPath(context);
  if (!path) {
    return invalidID("comment");
  }
  return proxyGoAPI(request, path, "DELETE");
}
