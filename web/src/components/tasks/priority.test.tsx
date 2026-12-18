import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { PrioritySelect, descriptionText, isPriority } from "./priority";

describe("isPriority", () => {
  it.each(["highest", "high", "medium", "low", "lowest"])("accepts %s", (value) => {
    expect(isPriority(value)).toBe(true);
  });

  it.each([["urgent"], ["High"], [""], [null], [undefined], [1]])(
    "rejects %j",
    (value) => {
      expect(isPriority(value)).toBe(false);
    },
  );
});

describe("descriptionText", () => {
  it("removes tags", () => {
    expect(descriptionText("<strong>Bold</strong> and <em>italic</em>")).toBe(
      "Bold and italic",
    );
  });

  it("turns block ends and line breaks into spaces", () => {
    expect(
      descriptionText("<p>One</p><p>Two</p><ul><li>a</li><li>b</li></ul>x<br>y<br/>z"),
    ).toBe("One Two a b x y z");
    expect(descriptionText("<h2>Title</h2><blockquote>q</blockquote><pre>c</pre>d")).toBe(
      "Title q c d",
    );
  });

  it("decodes entities", () => {
    expect(descriptionText("a&nbsp;b &lt;tag&gt; &quot;q&quot; it&#39;s &amp; more")).toBe(
      "a b <tag> \"q\" it's & more",
    );
  });

  it("decodes &amp; last, so an escaped entity stays literal", () => {
    expect(descriptionText("&amp;lt;")).toBe("&lt;");
  });

  it("collapses and trims whitespace", () => {
    expect(descriptionText("  <p>  a \n\t b  </p>  ")).toBe("a b");
  });

  it("returns an empty string for empty markup", () => {
    expect(descriptionText("<p></p>")).toBe("");
  });
});

describe("PrioritySelect", () => {
  it("shows the value and reports a new choice", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<PrioritySelect value="medium" onChange={onChange} />);

    const trigger = screen.getByRole("combobox", { name: "Priority" });
    expect(trigger).toHaveTextContent("Medium");

    await user.click(trigger);
    await user.click(screen.getByRole("option", { name: "High" }));

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("high");
  });
});
