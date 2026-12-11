import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

async function statusesPath(context: RouteContext): Promise<string | null> {
  const { id } = await context.params;
  return isID(id) ? `/boards/${id}/statuses` : null;
}

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await statusesPath(context);
  if (!path) {
    return invalidID("board");
  }
  return proxyGoAPI(request, path, "GET");
}

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await statusesPath(context);
  if (!path) {
    return invalidID("board");
  }
  return proxyGoAPI(request, path, "POST");
}
