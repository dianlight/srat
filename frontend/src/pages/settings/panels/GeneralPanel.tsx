import AutorenewIcon from "@mui/icons-material/Autorenew";
import ScienceOutlinedIcon from "@mui/icons-material/ScienceOutlined";
import {
  Box,
  CircularProgress,
  Stack,
  Tooltip,
  Typography,
} from "@mui/material";
import IconButton from "@mui/material/IconButton";
import InputAdornment from "@mui/material/InputAdornment";
import { useFormContext } from "react-hook-form";
import { SelectElement, TextFieldElement } from "react-hook-form-mui";

import { TabIDs } from "../../../store/locationState";
import {
  Ha_native_storage_mode,
  type Settings as ApiSettings,
  Standard_share_names,
  type SystemCapabilities,
  useGetApiCapabilitiesQuery,
  useGetApiHostnameQuery,
} from "../../../store/sratApi";
import { SettingSwitchRow } from "../components/SettingSwitchRow";
import { HOSTNAME_REGEX, WORKGROUP_REGEX } from "../settingsConfig";

type GeneralPanelProps = {
  readOnly: boolean;
};

export function GeneralPanel({ readOnly }: GeneralPanelProps) {
  const { control, setValue, watch } = useFormContext<ApiSettings>();
  const experimentalLabMode = Boolean(watch("experimental_lab_mode"));
  const { data: capabilities } = useGetApiCapabilitiesQuery();
  const haNativeStorageSupported = Boolean(
    (capabilities as SystemCapabilities)?.ha_native_storage_supported,
  );
  const labLabel = (text: string) => (
    <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
      <Typography component="span">{text}</Typography>
      <ScienceOutlinedIcon color="warning" fontSize="small" />
    </Stack>
  );
  const smartBackend =
    (capabilities as SystemCapabilities)?.smart_backend ?? "legacy";
  const {
    data: hostname,
    isLoading: isHostnameFetching,
    refetch: triggerGetSystemHostname,
  } = useGetApiHostnameQuery();

  const handleFetchHostname = async () => {
    if (readOnly || isHostnameFetching) return;
    try {
      await triggerGetSystemHostname().unwrap();
      setValue("hostname", hostname?.toString(), {
        shouldDirty: true,
        shouldValidate: true,
      });
    } catch (error) {
      console.error("Failed to fetch hostname:", error);
    }
  };

  const commonProps = { control, disabled: readOnly };

  return (
    <Stack spacing={3}>
      {/* Hostname */}
      <Box data-tutor={`reactour__tab${TabIDs.SETTINGS}__step3`}>
        <TextFieldElement
          size="small"
          sx={{ display: "flex" }}
          name="hostname"
          label="Hostname"
          required
          rules={{
            required: "Hostname is required.",
            pattern: {
              value: HOSTNAME_REGEX,
              message:
                "Invalid hostname. Use alphanumeric characters and hyphens (not at start/end). Max 63 chars.",
            },
            maxLength: {
              value: 63,
              message: "Hostname cannot exceed 63 characters.",
            },
          }}
          slotProps={{
            input: {
              endAdornment: (
                <InputAdornment position="end">
                  <Tooltip title="Fetch current system hostname">
                    <span>
                      <IconButton
                        aria-label="fetch system hostname"
                        onClick={handleFetchHostname}
                        edge="end"
                        disabled={readOnly || isHostnameFetching}
                        data-tutor={`reactour__tab${TabIDs.SETTINGS}__step4`}
                      >
                        {isHostnameFetching ? (
                          <CircularProgress size={20} />
                        ) : (
                          <AutorenewIcon />
                        )}
                      </IconButton>
                    </span>
                  </Tooltip>
                </InputAdornment>
              ),
            },
          }}
          {...commonProps}
        />
      </Box>

      {/* Workgroup */}
      <TextFieldElement
        size="small"
        sx={{ display: "flex" }}
        name="workgroup"
        label="Workgroup"
        required
        rules={{
          required: "Workgroup is required.",
          pattern: {
            value: WORKGROUP_REGEX,
            message:
              "Invalid workgroup name. Use alphanumeric characters and hyphens (not at start/end). Max 15 chars.",
          },
          maxLength: {
            value: 15,
            message: "Workgroup name cannot exceed 15 characters.",
          },
        }}
        {...commonProps}
      />

      {/* Local Master */}
      <Tooltip
        title={
          <>
            <Typography variant="h6" component="div">
              Enable Local Master
            </Typography>
            <Typography variant="body2">
              This option allows nmbd(8) to try and become a local master
              browser on a subnet. If set to no then nmbd will not attempt to
              become a local master browser on a subnet and will also lose in
              all browsing elections. By default this value is set to yes.
              Setting this value to yes doesn't mean that Samba will become the
              local master browser on a subnet, just that nmbd will participate
              in elections for local master browser.
            </Typography>
            <Typography variant="body2">
              Setting this value to no will cause nmbd never to become a local
              master browser.
            </Typography>
          </>
        }
      >
        <SettingSwitchRow
          ariaLabel="Local Master"
          label="Local Master"
          name="local_master"
          {...commonProps}
        />
      </Tooltip>

      {/* Compatibility Mode */}
      <Box data-tutor={`reactour__tab${TabIDs.SETTINGS}__step7`}>
        <SettingSwitchRow
          ariaLabel="Compatibility Mode"
          id="compatibility_mode"
          label="Compatibility Mode"
          name="compatibility_mode"
          {...commonProps}
        />
      </Box>

      {/* Allow Guest */}
      <SettingSwitchRow
        ariaLabel="Allow Guest"
        id="allow_guest"
        label="Allow Guest"
        name="allow_guest"
        {...commonProps}
      />

      {/* Samba mDNS Announce (master switch) */}
      <Tooltip
        title={
          <>
            <Typography variant="h6" component="div">
              Samba mDNS Announce
            </Typography>
            <Typography variant="body2">
              Announce this Samba server on the local network using mDNS
              (Zeroconf). When enabled, other devices can discover the server
              automatically.
            </Typography>
            <Typography variant="body2" sx={{ mt: 1 }}>
              The announcement is made either through the Home Assistant custom
              component or directly by the add-on, depending on the proxy
              setting in the Home Assistant section.
            </Typography>
          </>
        }
      >
        <SettingSwitchRow
          ariaLabel="Samba mDNS Announce"
          control={control}
          disabled={readOnly}
          label="Samba mDNS Announce"
          name="mdns_registration"
        />
      </Tooltip>

      {/* SMART */}
      <Tooltip
        title={
          <>
            <Typography variant="h6" component="div">
              SMART Integration
            </Typography>
            <Typography variant="body2">
              Controls whether SRAT collects SMART data from disks. Disable to
              prevent idle disks from spinning up.
            </Typography>
            <Typography variant="body2" sx={{ mt: 1 }}>
              The active backend is detected at startup and is read-only:{" "}
              <strong>direct</strong> uses the <code>libsmartmon_go.so</code>{" "}
              library backend, <strong>legacy</strong> shells out to the{" "}
              <code>smartctl</code> executable.
            </Typography>
            <Typography variant="body2" sx={{ mt: 1 }}>
              Active backend: <strong>{smartBackend}</strong>
              {smartBackend === "direct"
                ? " (lib backend)"
                : " (smartctl exec)"}
            </Typography>
          </>
        }
      >
        <Box>
          <SettingSwitchRow
            ariaLabel="SMART enabled"
            id="smart_on"
            label="SMART enabled"
            name="smart_on"
            {...commonProps}
          />
        </Box>
      </Tooltip>

      {/* Standard Share Names */}
      <Tooltip
        title={
          <>
            <Typography variant="h6" component="div">
              Standard Share Names
            </Typography>
            <Typography variant="body2">
              Controls which standard share names Samba exposes for app data and
              app configuration directories.
            </Typography>
            <Typography variant="body2" sx={{ mt: 1 }}>
              <strong>Both</strong>: Exposes the legacy names (addons,
              addon_configs) and the new names (local_apps, app_configs).
              Default.
            </Typography>
            <Typography variant="body2" sx={{ mt: 0.5 }}>
              <strong>Old</strong>: Exposes only the legacy names.
            </Typography>
            <Typography variant="body2" sx={{ mt: 0.5 }}>
              <strong>New</strong>: Exposes only the new names. Recommended once
              you have migrated your workflows.
            </Typography>
          </>
        }
      >
        <SelectElement
          label="Standard Share Names"
          name="standard_share_names"
          size="small"
          fullWidth
          options={[
            {
              id: Standard_share_names.Both,
              label: "Both (legacy + new)",
            },
            {
              id: Standard_share_names.Old,
              label: "Old (addons, addon_configs)",
            },
            {
              id: Standard_share_names.New,
              label: "New (local_apps, app_configs)",
            },
          ]}
          {...commonProps}
        />
      </Tooltip>

      <Tooltip
        title={
          <>
            <Typography variant="h6" component="div">
              Experimental Lab Mode
            </Typography>
            <Typography variant="body2">
              Reveals unstable and advanced SRAT features that are still being
              tested, such as the `smb.conf` view and selected Home Assistant
              integration tools.
            </Typography>
            <Typography variant="body2" sx={{ mt: 1 }}>
              Production builds default this off. Non-production builds default
              it on once, and you can change it any time afterwards.
            </Typography>
          </>
        }
      >
        <SettingSwitchRow
          ariaLabel="Experimental Lab Mode"
          id="experimental_lab_mode"
          label={
            <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
              <Typography component="span">Experimental Lab Mode</Typography>
              <ScienceOutlinedIcon color="warning" fontSize="small" />
            </Stack>
          }
          name="experimental_lab_mode"
          {...commonProps}
        />
      </Tooltip>

      {experimentalLabMode ? (
        <Tooltip
          title={
            <>
              <Typography variant="h6" component="div">
                HA Native Storage
              </Typography>
              <Typography variant="body2">
                Chooses the backend for local disks. <strong>Auto</strong>{" "}
                offers both backends when the Home Assistant version supports
                native storage (HA preselected) and keeps HA mount detection on.{" "}
                <strong>Home Assistant only</strong> requires support; nothing
                can be mounted without it. <strong>SRAT local only</strong>{" "}
                disables HA mount detection and always mounts under /mnt.
              </Typography>
              <Typography variant="body2" sx={{ mt: 1 }}>
                Detected HA version support:{" "}
                {haNativeStorageSupported ? "yes" : "no"}.
              </Typography>
            </>
          }
        >
          <SelectElement
            label={labLabel("HA Native Storage")}
            name="ha_native_storage_mode"
            size="small"
            fullWidth
            options={[
              { id: Ha_native_storage_mode.Auto, label: "Auto (recommended)" },
              {
                id: Ha_native_storage_mode.On,
                label: "Home Assistant only",
              },
              { id: Ha_native_storage_mode.Off, label: "SRAT local only" },
            ]}
            {...commonProps}
          />
        </Tooltip>
      ) : null}
    </Stack>
  );
}
