import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; statusId: string }>;
};


async function statusPath(context: RouteContext): Promise<string | Response> {
  const { id, statusId } = await context.params;

  if (!isID(id)) {
    return invalidID("board");
  }
  if (!isID(statusId)) {
    return invalidID("status");
  }
  return `/boards/${id}/statuses/${statusId}`;
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await statusPath(context);
  return typeof path === "string" ? proxyGoAPI(request, path, "PATCH") : path;
}

// DELETE forwards only the target column for the deleted column's tasks.
export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await statusPath(context);
  if (typeof path !== "string") return path;

  const target = new URL(request.url).searchParams.get("target_status_id");
  if (target !== null && !isID(target)) {
    return invalidID("target status");
  }

  const query = target === null ? "" : `?target_status_id=${target}`;
  return proxyGoAPI(request, `${path}${query}`, "DELETE");
}
