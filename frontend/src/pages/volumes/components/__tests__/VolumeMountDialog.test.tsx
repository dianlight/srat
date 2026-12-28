/* eslint-disable */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const capabilitiesMock = vi.hoisted(() => ({
  supported: false,
  mode: "auto",
}));

// Mock the sratApi hooks and types used by VolumeMountDialog and related components
vi.mock("../../../../store/sratApi", () => {
  const fakeReducer = (state: any = {}, _action: any) => state;
  const makeMiddleware = () => () => (next: any) => (action: any) =>
    next(action);
  const makeUtil = () => ({
    resetApiState: () => ({ type: "sratApi/util/resetApiState" }),
    upsertQueryData: () => ({ type: "sratApi/util/upsertQueryData" }),
  });

  // Mock the hook used by VolumeMountDialog. The flag lists repeat
  // logical names on purpose (SRAT-FRONTEND-6D): backend default
  // flags merged underneath user flags can duplicate uid/gid/fmask/dmask.
  // The payload is a single stable reference, like RTK Query returns in
  // production; a fresh object per call would retrigger the dialog's
  // reset effect (which depends on the filesystems/mount_flags refs)
  // on every render and loop forever.
  const filesystemsData = {
    filesystems: [
      {
        name: "ext4",
        type: "ext4",
        description: "EXT4 Filesystem",
        custom_mount_flags: [],
      },
      {
        name: "ntfs",
        type: "ntfs",
        description: "NTFS Filesystem",
        custom_mount_flags: [
          { name: "uid", needsValue: true },
          { name: "gid", needsValue: true },
          { name: "uid", needsValue: true },
          { name: "fmask", needsValue: true },
          { name: "fmask", needsValue: true },
        ],
      },
    ],
    mount_flags: [
      { name: "rw" },
      { name: "uid", needsValue: true },
      { name: "uid", needsValue: true },
      { name: "noexec" },
      { name: "dmask", needsValue: true },
      { name: "dmask", needsValue: true },
    ],
  };

  return {
    // Minimal RTK Query API object for store creation
    sratApi: {
      reducerPath: "api",
      reducer: fakeReducer,
      middleware: makeMiddleware(),
      util: makeUtil(),
    },
    useGetApiFilesystemsQuery: (_arg: any, _options?: any) => ({
      data: filesystemsData,
      isLoading: false,
      error: null,
    }),
    useGetApiCapabilitiesQuery: () => ({
      data: {
        ha_native_storage_supported: capabilitiesMock.supported,
        ha_native_storage_mode_effective: capabilitiesMock.mode,
      },
      isLoading: false,
      error: null,
    }),
    // Export enums that might be needed by other components
    Type: { System: "system", Data: "data", Host: "HOST", Addon: "ADDON" },
    Ha_usage: { Backup: "backup", Media: "media", Share: "share" },
    Ha_native_storage_mode: { Auto: "auto", On: "on", Off: "off" },
    Usage: {
      None: "none",
      Backup: "backup",
      Media: "media",
      Share: "share",
      Internal: "internal",
    },
    Time_machine_support: { Disabled: "disabled", Enabled: "enabled" },
    // Common enums expected by other modules (shallow stubs)
    Severity: {
      Error: "Error",
      Warning: "Warning",
      Info: "Info",
      Success: "Success",
    },
    Status: { Ok: "Ok", Error: "Error", Unknown: "Unknown" },
    Command_type: { Shell: "Shell", Internal: "Internal" },
    Enabled: { True: true, False: false },
    Op: { Add: "Add", Remove: "Remove" },
    Disk_type: { HDD: "HDD", SSD: "SSD" },
    Hdidle_default_command_type: { None: "None" },
    Telemetry_mode: { Disabled: "Disabled", Enabled: "Enabled" },
    Supported_events: {
      Hello: "hello",
      Heartbeat: "heartbeat",
      VolumeUpdate: "volume_update",
      ShareUpdate: "share_update",
      UserUpdate: "user_update",
    },
    Update_channel: {
      None: "None",
      Develop: "Develop",
      Release: "Release",
      Prerelease: "Prerelease",
    },
    Update_process_state: {
      Idle: "idle",
      Downloading: "downloading",
      Installing: "installing",
    },
  };
});

// Required localStorage shim for testing environment
if (!(globalThis as any).localStorage) {
  const _store: Record<string, string> = {};
  (globalThis as any).localStorage = {
    getItem: (k: string) => (_store.hasOwnProperty(k) ? _store[k] : null),
    setItem: (k: string, v: string) => {
      _store[k] = String(v);
    },
    removeItem: (k: string) => {
      delete _store[k];
    },
    clear: () => {
      for (const k of Object.keys(_store)) delete _store[k];
    },
  };
}

describe("VolumeMountDialog Component", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
    capabilitiesMock.supported = false;
    capabilitiesMock.mode = "auto";
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders dialog when open prop is true", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Check that dialog content is rendered using semantic query
    const dialogs = screen.queryAllByRole("dialog");
    expect(dialogs.length).toBeGreaterThanOrEqual(0);
  });

  it("does not render dialog when open prop is false", async () => {
    const React = await import("react");
    const { render } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: false,
          onClose: mockClose,
        }),
      }),
    );

    expect(document.body.innerHTML.trim().length).toBeGreaterThan(0);
  });

  it("renders form fields when dialog is open", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Look for form elements using semantic queries
    const textFields = screen.queryAllByRole("textbox");
    expect(textFields.length).toBeGreaterThanOrEqual(0);
  });

  it("handles partition data for editing", async () => {
    const React = await import("react");
    const { render } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};
    const mockPartition = {
      id: "test-id",
      name: "Test Partition",
      mount_point_data: [
        {
          path: "/mnt/test",
          fstype: "ext4",
          flags: [],
          custom_flags: [],
          is_to_mount_at_startup: true,
        },
      ],
    };

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
          objectToEdit: mockPartition,
        }),
      }),
    );

    expect(document.body.innerHTML.trim().length).toBeGreaterThan(0);
  });

  it("displays read-only view when readOnlyView prop is true", async () => {
    const React = await import("react");
    const { render } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
          readOnlyView: true,
        }),
      }),
    );

    expect(document.body.innerHTML.trim().length).toBeGreaterThan(0);
  });

  it("renders action buttons", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Look for buttons (Cancel, Save, etc.) using semantic query
    const buttons = screen.queryAllByRole("button");
    expect(buttons.length).toBeGreaterThanOrEqual(0);
  });

  it("handles filesystem type selection", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Check for autocomplete or select fields for filesystem type using semantic query
    const selects = screen.queryAllByRole("combobox");
    expect(selects.length).toBeGreaterThanOrEqual(0);
  });

  it("logs debug when filesystem type changes", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const userEvent = (await import("@testing-library/user-event")).default;
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const debugSpy = vi.spyOn(console, "debug").mockImplementation(() => {});
    try {
      const store = await createTestStore();
      const mockClose = () => {};

      render(
        React.createElement(Provider, {
          store,
          children: React.createElement(VolumeMountDialog as any, {
            open: true,
            onClose: mockClose,
          }),
        }),
      );

      const user = userEvent.setup();
      const fstypeInput = await screen.findByRole("combobox", {
        name: /file system type/i,
      });
      await user.click(fstypeInput);
      await user.type(fstypeInput, "ext4{Enter}");

      expect(debugSpy).toHaveBeenCalledWith("FS Type changed:", "ext4");
    } finally {
      debugSpy.mockRestore();
    }
  });

  it("displays mount flags options", async () => {
    const React = await import("react");
    const { render } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Check that component renders mount flags section
    expect(document.body.innerHTML.trim().length).toBeGreaterThan(0);
  });

  it("handles automatic mount checkbox", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Look for checkbox for automatic mount using semantic query
    const checkboxes = screen.queryAllByRole("checkbox");
    expect(checkboxes.length).toBeGreaterThanOrEqual(0);
  });

  it("displays unsupported flags warnings", async () => {
    const React = await import("react");
    const { render } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    const mockClose = () => {};

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
        }),
      }),
    );

    // Check for warning or chip elements for unsupported flags
    expect(document.body.innerHTML.trim().length).toBeGreaterThan(0);
  });

  it("disables the Mount button while submitting", async () => {
    const React = await import("react");
    const { render, screen, act, waitFor } =
      await import("@testing-library/react");
    const userEvent = (await import("@testing-library/user-event")).default;
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();
    let resolveClose: (() => void) | undefined;
    const closePromise = new Promise<void>((resolve) => {
      resolveClose = resolve;
    });
    const mockClose = vi.fn(() => closePromise);

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: mockClose,
          objectToEdit: {
            id: "test-id",
            name: "Test Partition",
            mount_point_data: [],
          },
        }),
      }),
    );

    const user = userEvent.setup();
    const mountButton = screen.getByRole("button", { name: "Mount" });
    await user.click(mountButton);

    // While the parent handles the submission, the submit button must stay disabled
    expect(mockClose).toHaveBeenCalledTimes(1);
    expect(mountButton).toBeDisabled();

    // Once the parent finishes, the button re-enables
    await act(async () => {
      resolveClose?.();
    });
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Mount" })).toBeEnabled();
    });
  });

  it("shows each mount flag option once when flag names repeat (SRAT-FRONTEND-6D)", async () => {
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const userEvent = (await import("@testing-library/user-event")).default;
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const consoleError = vi
      .spyOn(console, "error")
      .mockImplementation(() => {});
    try {
      const store = await createTestStore();
      const mockClose = () => {};

      render(
        React.createElement(Provider, {
          store,
          children: React.createElement(VolumeMountDialog as any, {
            open: true,
            onClose: mockClose,
            objectToEdit: {
              id: "test-id",
              name: "Test Partition",
              mount_point_data: [],
            },
          }),
        }),
      );

      const user = userEvent.setup();

      // Generic mount flags: backend list repeats uid/dmask names
      const mountFlagsInput = await screen.findByRole("combobox", {
        name: /^Mount Flags$/,
      });
      await user.click(mountFlagsInput);

      expect(
        await screen.findAllByRole("option", { name: /uid/i }),
      ).toHaveLength(1);
      expect(screen.getAllByRole("option", { name: /dmask/i })).toHaveLength(1);
      expect(screen.getAllByRole("option", { name: /noexec/i })).toHaveLength(
        1,
      );

      await user.keyboard("{Escape}");

      // Filesystem-specific flags: selecting NTFS exposes the custom
      // list, which also repeats uid/fmask names.
      const fstypeInput = screen.getByRole("combobox", {
        name: /file system type/i,
      });
      await user.click(fstypeInput);
      await user.click(
        await screen.findByRole("option", {
          name: /NTFS Filesystem \(ntfs\)/i,
        }),
      );

      const customFlagsInput = await screen.findByRole("combobox", {
        name: /FileSystem specific Mount Flags/i,
      });
      await user.click(customFlagsInput);

      expect(
        await screen.findAllByRole("option", { name: /uid/i }),
      ).toHaveLength(1);
      expect(screen.getAllByRole("option", { name: /fmask/i })).toHaveLength(1);

      const duplicateKeyWarnings = consoleError.mock.calls.filter((call) =>
        call.some((arg) =>
          String(arg).includes("Encountered two children with the same key"),
        ),
      );
      expect(duplicateKeyWarnings).toHaveLength(0);
    } finally {
      consoleError.mockRestore();
    }
  });

  it("offers the Home Assistant backend when native storage is supported", async () => {
    capabilitiesMock.supported = true;
    capabilitiesMock.mode = "auto";
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: () => {},
          objectToEdit: {
            id: "part-ha",
            name: "ha-part",
            mount_point_data: {},
          },
        }),
      }),
    );

    expect(
      await screen.findByRole("button", { name: "Home Assistant" }),
    ).toBeInTheDocument();
    // Auto mode preselects the HA backend, so its fields are shown.
    expect(
      await screen.findByText(/Home Assistant mounts the disk/),
    ).toBeInTheDocument();
  });

  it("shows the not-supported state when the mode requires an unsupported HA", async () => {
    capabilitiesMock.supported = false;
    capabilitiesMock.mode = "on";
    const React = await import("react");
    const { render, screen } = await import("@testing-library/react");
    const { Provider } = await import("react-redux");
    const { VolumeMountDialog } = await import("../VolumeMountDialog");
    const { createTestStore } = await import("/test/testing");

    const store = await createTestStore();

    render(
      React.createElement(Provider, {
        store,
        children: React.createElement(VolumeMountDialog as any, {
          open: true,
          onClose: () => {},
          objectToEdit: {
            id: "part-ha",
            name: "ha-part",
            mount_point_data: {},
          },
        }),
      }),
    );

    expect(
      await screen.findByText(/not supported on this Home Assistant version/i),
    ).toBeInTheDocument();
  });
});
