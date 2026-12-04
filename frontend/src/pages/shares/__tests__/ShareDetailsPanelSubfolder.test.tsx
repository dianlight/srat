/* eslint-disable */
import { describe, expect, it } from "vitest";

// The PR added the "Shared folder" row to the mount details panel (issue
// #184) but did not test it: a subfolder share must display the folder it
// actually exposes, while a whole-volume share must not show a redundant row.
describe("ShareDetailsPanel shared folder", () => {
  const buildShare = (subfolder?: string) =>
    ({
      name: "PHOTOS",
      usage: "share",
      subfolder,
      status: { is_valid: true, is_ha_mounted: false, is_hidden: false },
      mount_point_data: {
        disk_label: "DATA1",
        path: "/mnt/DATA1",
        device_id: "sda1",
        fstype: "ext4",
        is_mounted: true,
        is_write_supported: true,
      },
    }) as any;

  it("shows the folder a subfolder share exposes", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const userEvent = (await import("@testing-library/user-event")).default;
    const { ShareDetailsPanel } =
      // @ts-expect-error - Query param ensures a fresh module instance
      await import("../components/ShareDetailsPanel?share-details-subfolder-display");

    render(
      React.createElement(ShareDetailsPanel as any, {
        share: buildShare("Rodina/photos 2024"),
        shareKey: "photos",
      }),
    );

    await userEvent.setup().click(screen.getByLabelText(/show more/i) as any);
    expect(await screen.findByText("Shared folder")).toBeTruthy();
    expect(screen.getByText("/mnt/DATA1/Rodina/photos 2024")).toBeTruthy();
    expect(screen.getByText("/mnt/DATA1")).toBeTruthy();
  });

  it("omits the shared folder row for a whole-volume share", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const userEvent = (await import("@testing-library/user-event")).default;
    const { ShareDetailsPanel } =
      // @ts-expect-error - Query param ensures a fresh module instance
      await import("../components/ShareDetailsPanel?share-details-subfolder-none");

    render(
      React.createElement(ShareDetailsPanel as any, {
        share: buildShare(""),
        shareKey: "photos",
      }),
    );

    await userEvent.setup().click(screen.getByLabelText(/show more/i) as any);
    expect(await screen.findByText("/mnt/DATA1")).toBeTruthy();
    expect(screen.queryByText("Shared folder")).toBeNull();
  });
});
