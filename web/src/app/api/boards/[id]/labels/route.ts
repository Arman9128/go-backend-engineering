import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

async function labelsPath(context: RouteContext): Promise<string | null> {
  const { id } = await context.params;
  return isID(id) ? `/boards/${id}/labels` : null;
}

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await labelsPath(context);
  if (!path) {
    return invalidID("board");
  }
  return proxyGoAPI(request, path, "GET");
}

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await labelsPath(context);
  if (!path) {
    return invalidID("board");
  }
  return proxyGoAPI(request, path, "POST");
}
