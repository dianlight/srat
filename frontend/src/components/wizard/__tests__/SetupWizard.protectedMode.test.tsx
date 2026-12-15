import { getMswServer, renderWithTestStore } from "/test/testing";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { wsApi } from "../../../store/wsApi";
import { SetupWizard } from "../SetupWizard";

const diskWithPartition = {
  id: "disk-1",
  model: "TestDisk",
  partitions: {
    p1: {
      id: "p1",
      name: "Data",
      system: false,
      mount_point_data: {},
    },
  },
};

type WizardCalls = {
  settings: number;
  mount: number;
  share: number;
};

async function renderWizardWithHello(protectedMode: boolean) {
  const server = getMswServer();
  const calls: WizardCalls = { settings: 0, mount: 0, share: 0 };

  server.use(
    http.get(/.*\/api\/settings(?:\?.*)?$/, () =>
      HttpResponse.json({
        hostname: "mynas",
        workgroup: "WORKGROUP",
        telemetry_mode: "Disabled",
      }),
    ),
    http.get(/.*\/api\/users(?:\?.*)?$/, () =>
      HttpResponse.json([
        { is_admin: true, has_default_password: false, username: "admin" },
      ]),
    ),
    http.get(/.*\/api\/hostname(?:\?.*)?$/, () => HttpResponse.json("mynas")),
    http.get(/.*\/api\/nics(?:\?.*)?$/, () =>
      HttpResponse.json([
        {
          name: "eth0",
          addrs: [],
          flags: [],
          hardwareAddr: "",
          index: 0,
          mtu: 1500,
        },
      ]),
    ),
    http.get(/.*\/api\/volumes(?:\?.*)?$/, () =>
      HttpResponse.json([diskWithPartition]),
    ),
    http.get(/.*\/api\/telemetry\/internet-connection(?:\?.*)?$/, () =>
      HttpResponse.json(false),
    ),
    http.put(/.*\/api\/settings(?:\?.*)?$/, () => {
      calls.settings += 1;
      return HttpResponse.json({});
    }),
    http.post(/.*\/api\/volume\/mount(?:\?.*)?$/, () => {
      calls.mount += 1;
      return HttpResponse.json({
        path: "/mnt/Data",
        is_mounted: true,
        device_id: "p1",
      });
    }),
    http.post(/.*\/api\/share(?:\?.*)?$/, () => {
      calls.share += 1;
      return HttpResponse.json({ name: "Data" });
    }),
  );

  const user = userEvent.setup();
  const { store } = await renderWithTestStore(
    <SetupWizard open onClose={() => {}} allowSkip={false} />,
    {
      seedStore: async (testStore) => {
        await (testStore.dispatch as (action: unknown) => Promise<unknown>)(
          wsApi.util.upsertQueryData("getServerEvents", undefined, {
            hello: { protected_mode: protectedMode },
          } as never),
        );
      },
    },
  );

  return { calls, user, store };
}

async function advanceToFirstShare(user: ReturnType<typeof userEvent.setup>) {
  const hostnameInput = await screen.findByLabelText(/^hostname$/i);
  await waitFor(() => {
    expect((hostnameInput as HTMLInputElement).value.length).toBeGreaterThan(0);
  });

  await user.click(screen.getByRole("button", { name: /^next$/i }));

  const networkNext = await screen.findByRole("button", { name: /^next$/i });
  await user.click(networkNext);

  await screen.findByText(/select a partition to mount/i);
}

async function selectFirstPartition(user: ReturnType<typeof userEvent.setup>) {
  const partitionInput = screen.getByLabelText("Partition to Mount");
  await waitFor(() => expect(partitionInput).toBeEnabled());
  await user.click(partitionInput);
  await user.type(partitionInput, "Data");
  await user.click(
    await screen.findByRole("option", { name: /Data \(TestDisk\)/ }),
  );
}

async function finishWizard(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: /^next$/i }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: /^next$/i })).toBeEnabled(),
  );
  await user.click(screen.getByRole("button", { name: /^next$/i }));
  await user.click(screen.getByRole("button", { name: /^next$/i }));
  await user.click(screen.getByRole("button", { name: /^finish$/i }));
}

describe("SetupWizard protected mode", () => {
  it("does not attempt a mount and explains why when protected mode is on", async () => {
    const { calls, user } = await renderWizardWithHello(true);

    await advanceToFirstShare(user);

    expect(
      screen.getByText(/mounting partitions and creating shares is disabled/i),
    ).toBeTruthy();
    expect(screen.getByLabelText("Partition to Mount")).toBeDisabled();

    await finishWizard(user);

    await waitFor(() => expect(calls.settings).toBeGreaterThan(0));
    expect(calls.mount).toBe(0);
    expect(calls.share).toBe(0);
  });

  it("still mounts the first share when protected mode is off", async () => {
    const { calls, user } = await renderWizardWithHello(false);

    await advanceToFirstShare(user);

    expect(
      screen.queryByText(
        /mounting partitions and creating shares is disabled/i,
      ),
    ).toBeNull();

    await selectFirstPartition(user);

    await finishWizard(user);

    await waitFor(() => expect(calls.mount).toBe(1));
  });

  it("skips the mount when protected mode turns on after a share was selected", async () => {
    const { calls, user, store } = await renderWizardWithHello(false);

    await advanceToFirstShare(user);
    await selectFirstPartition(user);

    await act(async () => {
      await (store.dispatch as (action: unknown) => Promise<unknown>)(
        wsApi.util.upsertQueryData("getServerEvents", undefined, {
          hello: { protected_mode: true },
        } as never),
      );
    });

    expect(
      await screen.findByText(
        /mounting partitions and creating shares is disabled/i,
      ),
    ).toBeTruthy();

    await finishWizard(user);

    await waitFor(() => expect(calls.settings).toBeGreaterThan(0));
    expect(calls.mount).toBe(0);
    expect(calls.share).toBe(0);
  });
});
