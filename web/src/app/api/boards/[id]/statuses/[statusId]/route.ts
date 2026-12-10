import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; statusId: string }>;
};

const idPattern = /^[1-9]\d*$/;

async function statusPath(context: RouteContext): Promise<string | Response> {
  const { id, statusId } = await context.params;

  if (!idPattern.test(id)) {
    return Response.json({ error: "Invalid board ID" }, { status: 400 });
  }
  if (!idPattern.test(statusId)) {
    return Response.json({ error: "Invalid status ID" }, { status: 400 });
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
  if (target !== null && !idPattern.test(target)) {
    return Response.json({ error: "Invalid target status ID" }, { status: 400 });
  }

  const query = target === null ? "" : `?target_status_id=${target}`;
  return proxyGoAPI(request, `${path}${query}`, "DELETE");
}
