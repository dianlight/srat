import {
  Alert,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  Divider,
  Grid,
  Stack,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
} from "@mui/material";
import { type Key, useEffect, useState } from "react";
import {
  AutocompleteElement,
  FormContainer,
  SelectElement,
  SwitchElement,
  TextFieldElement,
  useFieldArray,
  useForm,
  useWatch,
} from "react-hook-form-mui";

import {
  type FilesystemsInfo,
  Ha_native_storage_mode,
  Ha_usage,
  type HaMountBackendRequest,
  type MountFlag,
  type MountPointData,
  type Partition,
  type SystemCapabilities,
  Type,
  useGetApiCapabilitiesQuery,
  useGetApiFilesystemsQuery,
} from "../../../store/sratApi";
import { decodeEscapeSequence } from "../../../utils/decodeEscapeSequence";
import { dedupeMountFlagsByName } from "../utils";

interface xMountPointData extends MountPointData {
  custom_flags_values: MountFlag[]; // Array of custom flags (enum) for the TextField
  backend: "local" | "ha";
  ha_name: string;
  ha_usage: Ha_usage;
  ha_read_only: boolean;
}

interface VolumeMountDialogProps {
  open: boolean;
  onClose: (data?: MountPointData) => void | Promise<void>;
  objectToEdit?: Partition;
  readOnlyView?: boolean;
}

export function VolumeMountDialog(props: VolumeMountDialogProps) {
  const formContext = useForm<xMountPointData>({
    defaultValues: {
      path: "",
      fstype: "",
      flags: [],
      custom_flags: [],
      custom_flags_values: [],
      is_to_mount_at_startup: false,
      backend: "local",
      ha_name: "",
      ha_usage: Ha_usage.Media,
      ha_read_only: false,
    }, // Default values for the form
  });
  const { control, watch, reset, setValue, formState } = formContext;
  const { fields, replace } = useFieldArray({
    control, // control props comes from useForm (optional: if you are using FormProvider)
    name: "custom_flags_values", // unique name for your Field Array
  });
  const fstype = useWatch({ control, name: "fstype" });
  const backend = useWatch({ control, name: "backend" });
  const isHABackend = backend === "ha";
  const { data: capabilities } = useGetApiCapabilitiesQuery(undefined, {
    skip: !props.open,
  });
  const haSupported = Boolean(
    (capabilities as SystemCapabilities)?.ha_native_storage_supported,
  );
  const haMode =
    (capabilities as SystemCapabilities)?.ha_native_storage_mode_effective ??
    Ha_native_storage_mode.Auto;
  const haOnly = haMode === Ha_native_storage_mode.On;
  const haDisabled = haMode === Ha_native_storage_mode.Off || !haSupported;
  const haNotSupported = haOnly && !haSupported;
  const preferredBackend: "local" | "ha" =
    haOnly || (haSupported && haMode !== Ha_native_storage_mode.Off)
      ? "ha"
      : "local";
  const [backendTouched, setBackendTouched] = useState(false);
  // Capabilities load asynchronously: apply the preferred backend once they
  // resolve unless the user already picked one.
  useEffect(() => {
    if (props.open && !backendTouched) {
      setValue("backend", preferredBackend);
    }
  }, [props.open, preferredBackend, backendTouched, setValue]);
  const {
    data: filesystems,
    isLoading: fsLoading,
    error: fsError,
  } = useGetApiFilesystemsQuery(undefined, { skip: !props.open });
  // Ensure we always have an array to avoid runtime errors when the query is skipped

  const [unsupported_flags, setUnsupportedFlags] = useState<MountFlag[]>([]); // Array of unsupported flags (string) for display only
  const [unsupported_custom_flags, setUnsupportedCustomFlags] = useState<
    MountFlag[]
  >([]); // Array of unsupported custom flags (string) for display only

  const [customMountFlagsOptions, setCustomMountFlagsOptions] = useState<
    MountFlag[]
  >([]);

  // Update customMountFlagsOptions when fstype changes (user interaction)
  useEffect(() => {
    if (props.open && !fsLoading) {
      const selectedFilesystem = (
        filesystems as FilesystemsInfo
      )?.filesystems?.find((fs) => fs.type === fstype);
      // Dedupe by name: repeated logical names (e.g. uid/gid/fmask/dmask
      // defaults merged under user flags) would otherwise collide as
      // Autocomplete option keys (SRAT-FRONTEND-6D).
      setCustomMountFlagsOptions(
        dedupeMountFlagsByName(selectedFilesystem?.custom_mount_flags),
      );
    }
    // filesystems intentionally omitted: RTK Query returns stable refs in production;
    // initial population is handled by the objectToEdit effect below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    props.open,
    fstype,
    fsLoading,
    (filesystems as FilesystemsInfo)?.filesystems?.find,
  ]);

  // Use useEffect to update form values when objectToEdit changes or dialog opens
  useEffect(() => {
    if (props.open && props.objectToEdit) {
      const suggestedName = decodeEscapeSequence(
        props.objectToEdit.name || props.objectToEdit.id || "new_mount",
      );
      const sanitizedName = suggestedName.replace(/[\s\\/:"*?<>|]+/g, "_");
      const existingMountData = Object.values(
        props.objectToEdit.mount_point_data || {},
      )[0];

      if (existingMountData?.fstype) {
        // If existing fstype is set, ensure it's in the filesystems list
        const fsCurrent = fsLoading
          ? undefined
          : (filesystems as FilesystemsInfo)?.filesystems?.find(
              (fs) => fs.type === existingMountData.fstype,
            );
        if (fsCurrent) {
          setUnsupportedFlags([]); // Reset before checking
          setUnsupportedCustomFlags([]); // Reset before checking
          // Check existing flags against supported flags for this FS
          existingMountData?.flags?.forEach((flag) => {
            if (flag.name === "rw") return; // "rw" is a common default flag that may not be listed but should not be considered unsupported
            if (
              !(filesystems as FilesystemsInfo)?.mount_flags?.find(
                (flagItem) => flagItem.name === flag.name,
              )
            ) {
              setUnsupportedFlags((prev) => [...prev, flag]);
            }
          });
          existingMountData?.custom_flags?.forEach((flag) => {
            if (flag.name === "rw") return; // "rw" is a common default flag that may not be listed but should not be considered unsupported

            if (
              !fsCurrent.custom_mount_flags?.find(
                (flagItem) => flagItem.name === flag.name,
              )
            ) {
              setUnsupportedCustomFlags((prev) => [...prev, flag]);
            }
          });
        } else {
          // FSType not found in current list, consider all flags unsupported
          setUnsupportedFlags(existingMountData?.flags || []);
          setUnsupportedCustomFlags(existingMountData?.custom_flags || []);
        }
      }

      reset({
        path: existingMountData?.path || `/mnt/${sanitizedName}`,
        fstype:
          existingMountData?.fstype || props.objectToEdit?.fs_type || undefined, // Use existing or let backend detect
        flags: existingMountData?.flags || [], // Keep numeric flags if needed internally
        custom_flags: existingMountData?.custom_flags || [], // Keep numeric flags if needed internally
        custom_flags_values: [], // Will be populated by `replace` below
        is_to_mount_at_startup:
          existingMountData?.is_to_mount_at_startup || false, // Initialize the switch state
        backend: preferredBackend,
        ha_name: sanitizedName,
        ha_usage: Ha_usage.Media,
        ha_read_only: false,
      });

      const valueFlags = ([] as MountFlag[]).concat(
        existingMountData?.custom_flags || [],
        existingMountData?.flags || [],
      );
      replace(
        valueFlags.filter((v) => v.needsValue).map((flag) => ({ ...flag })),
      ); // Ensure we pass new objects to replace
      setBackendTouched(false);
    } else if (!props.open) {
      setBackendTouched(false);
      setUnsupportedCustomFlags([]);
      setUnsupportedFlags([]);
      reset({
        path: "",
        fstype: "",
        flags: [],
        custom_flags: [],
        custom_flags_values: [],
        is_to_mount_at_startup: false,
        backend: "local",
        ha_name: "",
        ha_usage: Ha_usage.Media,
        ha_read_only: false,
      }); // Reset to default values when closing
    }
  }, [
    props.open,
    props.objectToEdit,
    reset,
    replace,
    fsLoading,
    (filesystems as FilesystemsInfo)?.mount_flags?.find,
    (filesystems as FilesystemsInfo)?.filesystems?.find,
    (filesystems as FilesystemsInfo)?.filesystems,
    (filesystems as FilesystemsInfo)?.mount_flags,
  ]); // eslint-disable-line react-hooks/exhaustive-deps

  async function handleCloseSubmit(formData: xMountPointData) {
    if (props.readOnlyView) {
      props.onClose();
      return;
    }
    if (!props.objectToEdit) {
      console.error("Mount dialog submitted without an objectToEdit.");
      props.onClose();
      return;
    }

    const custom_flags = (formData.custom_flags || []).map((flag) => {
      if (
        formData.custom_flags_values &&
        formData.custom_flags_values.length > 0
      ) {
        const flagValue = formData.custom_flags_values.find(
          (fv) => fv.name === flag.name,
        );
        return {
          ...flag,
          value: flagValue ? flagValue.value : "", // Use the value from custom_flags_values if available
        };
      }
      return flag; // Return the flag as is if no custom values are provided
    });

    if (isHABackend) {
      const haRequest: HaMountBackendRequest = {
        name: formData.ha_name,
        ha_usage: formData.ha_usage,
        read_only: formData.ha_read_only,
      };
      await props.onClose({
        path: "",
        root: "/",
        is_mounted: false,
        type: Type.Host,
        ha_mount_backend: haRequest,
      });
      return;
    }

    const existingMountData = Object.values(
      props.objectToEdit.mount_point_data || {},
    )[0] as MountPointData | undefined;
    const submitData: MountPointData = {
      path: formData.path,
      root: "/",
      fstype: formData.fstype || undefined,
      flags: formData.flags,
      custom_flags: custom_flags,
      is_mounted: existingMountData?.is_mounted ?? false,
      //device: props.objectToEdit.device, // Ensure device name is included
      is_to_mount_at_startup: formData.is_to_mount_at_startup, // Include the switch value in submitted data
      type: Type.Addon,
    };
    // Keep the submit button disabled (formState.isSubmitting) until the
    // parent has finished handling the submission.
    await props.onClose(submitData);
  }

  function handleCancel() {
    props.onClose(); // Call onClose without data
  }

  const partitionNameDecoded = decodeEscapeSequence(
    props.objectToEdit?.name ||
      props.objectToEdit?.legacy_device_name ||
      "Unnamed Partition",
  );
  const partitionId = props.objectToEdit?.id || "N/A";

  const getMountFlagLabel = (option: MountFlag) =>
    option ? option.name : "Unnamed Option";

  const renderMountFlagOption = (
    { key, ...restProps }: { key: Key },
    option: MountFlag,
  ) =>
    option ? (
      <li key={key} {...restProps}>
        <Tooltip title={option?.description || ""}>
          <span>
            {option?.name || "Unnamed Option"}{" "}
            {option?.needsValue ? (
              <span
                style={{
                  fontSize: "0.8em",
                  color: "#888",
                }}
              >
                (Requires Value)
              </span>
            ) : null}
          </span>
        </Tooltip>
      </li>
    ) : (
      <li key={key} {...restProps}>
        Error: Invalid Option
      </li>
    );

  const renderMountFlagTags = (
    values: MountFlag[],
    getTagProps: (params: { index: number }) => Record<string, unknown>,
    withNeedsValueColor = false,
  ) =>
    values
      .filter((option) => option != null)
      .map((option, index) => {
        const { key, ...tagProps } = getTagProps({
          index,
        });
        return (
          <Chip
            color={
              withNeedsValueColor && option.needsValue ? "warning" : "default"
            }
            key={key as React.Key}
            variant="filled"
            label={option?.name || "error"}
            size="small"
            {...tagProps}
          />
        );
      });

  return (
    <Dialog open={props.open} onClose={handleCancel} maxWidth="sm" fullWidth>
      <DialogTitle>
        {props.readOnlyView ? "View Mount Settings: " : "Mount Volume: "}{" "}
        {partitionNameDecoded} ({partitionId})
      </DialogTitle>
      <FormContainer formContext={formContext} onSuccess={handleCloseSubmit}>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            <DialogContentText>
              Configure mount options for the volume.
            </DialogContentText>
            {haNotSupported ? (
              <Alert severity="warning">
                HA-native storage is not supported on this Home Assistant
                version. Switch the storage mode to Auto or SRAT local only in
                Settings.
              </Alert>
            ) : (
              !haDisabled &&
              !haOnly && (
                <ToggleButtonGroup
                  exclusive
                  size="small"
                  value={backend}
                  onChange={(_event, value) => {
                    if (value) {
                      setBackendTouched(true);
                      setValue("backend", value, { shouldDirty: true });
                    }
                  }}
                >
                  <ToggleButton value="ha">Home Assistant</ToggleButton>
                  <ToggleButton value="local">SRAT local (/mnt)</ToggleButton>
                </ToggleButtonGroup>
              )
            )}
            {isHABackend && (
              <Grid container spacing={2}>
                <Grid size={{ xs: 12 }}>
                  <Typography variant="body2" color="text.secondary">
                    Home Assistant mounts the disk and exposes it under /media,
                    /share or /backup.
                  </Typography>
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <TextFieldElement
                    size="small"
                    fullWidth
                    name="ha_name"
                    label="Mount name"
                    control={control}
                    disabled={props.readOnlyView}
                    required
                    rules={{
                      required: "Mount name is required.",
                      pattern: {
                        value: /^[A-Za-z0-9_-]+$/,
                        message: "Use letters, digits, _ or -.",
                      },
                    }}
                    slotProps={{ inputLabel: { shrink: true } }}
                  />
                </Grid>
                <Grid size={{ xs: 12, sm: 6 }}>
                  <SelectElement
                    size="small"
                    fullWidth
                    name="ha_usage"
                    label="Usage"
                    control={control}
                    disabled={props.readOnlyView}
                    options={[
                      { id: Ha_usage.Media, label: "Media" },
                      { id: Ha_usage.Share, label: "Share" },
                      { id: Ha_usage.Backup, label: "Backup" },
                    ]}
                  />
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <SwitchElement
                    name="ha_read_only"
                    label="Read only"
                    control={control}
                    disabled={props.readOnlyView}
                  />
                </Grid>
              </Grid>
            )}
            {!isHABackend && (
              <Grid container spacing={2}>
                <Grid size={{ xs: 12, sm: 12 }}>
                  <AutocompleteElement
                    name="fstype"
                    label="File System Type"
                    control={control}
                    options={
                      fsLoading
                        ? []
                        : (filesystems as FilesystemsInfo)?.filesystems?.map(
                            (fs) => ({
                              label: `${fs.description} (${fs.name})`,
                              id: fs.type,
                            }),
                          ) || []
                    }
                    matchId={true}
                    autocompleteProps={{
                      freeSolo: true,
                      disabled: props.readOnlyView,
                      size: "small",
                      onChange: (_event, value) => {
                        if (props.readOnlyView) return;
                        if (process.env.NODE_ENV !== "production")
                          console.debug("FS Type changed:", value);
                        setValue("custom_flags", []); // Clear custom flags when FS type changes
                        setValue("custom_flags_values", []); // Clear custom flags values when FS type changes
                        replace([]); // Clear field array for custom flag values
                      },
                    }}
                    textFieldProps={{
                      disabled: props.readOnlyView,
                      helperText: fsError
                        ? "Error loading filesystems"
                        : fsLoading
                          ? "Loading..."
                          : "Leave blank to auto-detect",
                      error: !!fsError,
                      slotProps: { inputLabel: { shrink: true } },
                    }}
                  />
                </Grid>
                <Grid size={{ xs: 12, sm: 6 }}>
                  <AutocompleteElement<
                    MountFlag,
                    true,
                    false,
                    false,
                    "div",
                    xMountPointData,
                    "flags"
                  >
                    multiple
                    name="flags"
                    label="Mount Flags"
                    options={
                      fsLoading
                        ? []
                        : dedupeMountFlagsByName(
                            (filesystems as FilesystemsInfo)?.mount_flags,
                          )
                    }
                    control={control}
                    autocompleteProps={{
                      disabled: props.readOnlyView,
                      size: "small",
                      limitTags: 7,
                      getOptionLabel: getMountFlagLabel,
                      getOptionKey: (option: MountFlag) => option.name,
                      renderOption: renderMountFlagOption,
                      isOptionEqualToValue: (option, value) =>
                        option?.name === value?.name,
                      renderValue: (values, getTagProps) =>
                        renderMountFlagTags(values as MountFlag[], getTagProps),
                    }}
                    textFieldProps={{
                      disabled: props.readOnlyView,
                      slotProps: { inputLabel: { shrink: true } },
                    }}
                  />

                  {unsupported_flags.length > 0 && (
                    <Typography
                      color="error"
                      sx={{
                        fontSize: "0.8em",
                      }}
                    >
                      Unknown Flags:{" "}
                      {unsupported_flags?.map((flag) => flag.name).join(", ")}
                    </Typography>
                  )}
                </Grid>
                <Grid size={{ xs: 12, sm: 6 }}>
                  {!fsLoading && customMountFlagsOptions.length > 0 && (
                    <AutocompleteElement<
                      MountFlag,
                      true,
                      false,
                      false,
                      "div",
                      xMountPointData,
                      "custom_flags"
                    >
                      multiple
                      name="custom_flags"
                      label="FileSystem specific Mount Flags"
                      options={fsLoading ? [] : customMountFlagsOptions}
                      control={control}
                      autocompleteProps={{
                        disabled: props.readOnlyView,
                        size: "small",
                        limitTags: 7,
                        getOptionLabel: getMountFlagLabel,
                        getOptionKey: (option: MountFlag) => option.name,
                        renderOption: renderMountFlagOption,
                        isOptionEqualToValue: (option, value) =>
                          option.name === value.name,
                        renderValue: (values, getTagProps) =>
                          renderMountFlagTags(
                            values as MountFlag[],
                            getTagProps,
                            true,
                          ),
                        onChange: props.readOnlyView
                          ? undefined
                          : (_event, value) => {
                              const flagsWithValue = (
                                value as MountFlag[]
                              ).filter((v) => v.needsValue);
                              const currentFieldValues =
                                watch("custom_flags_values") || [];

                              // Filter out existing values for flags that are no longer selected
                              const newFieldValues = currentFieldValues.filter(
                                (fv) =>
                                  flagsWithValue.some(
                                    (selectedFlag) =>
                                      selectedFlag.name === fv.name,
                                  ),
                              );

                              // Add new placeholders for newly selected flags that need values
                              flagsWithValue.forEach((selectedFlag) => {
                                if (
                                  !newFieldValues.some(
                                    (fv) => fv.name === selectedFlag.name,
                                  )
                                ) {
                                  newFieldValues.push({
                                    ...selectedFlag,
                                    value: selectedFlag.value || "",
                                  }); // Use existing value or empty
                                }
                              });
                              replace(newFieldValues);
                              setValue("custom_flags", value as MountFlag[], {
                                shouldDirty: true,
                              }); // also update the custom_flags themselves
                            },
                      }}
                      textFieldProps={{
                        disabled: props.readOnlyView,
                        slotProps: { inputLabel: { shrink: true } },
                      }}
                    />
                  )}
                  {unsupported_custom_flags.length > 0 && (
                    <Typography
                      color="error"
                      sx={{
                        fontSize: "0.8em",
                      }}
                    >
                      Unknown Flags:{" "}
                      {unsupported_custom_flags
                        ?.map((flag) => flag.name)
                        .join(", ")}
                    </Typography>
                  )}
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <Divider />
                </Grid>
                {fields.map((field, index) => (
                  <Grid size={{ xs: 12, sm: 6 }} key={`${field.id}_edit_`}>
                    <TextFieldElement
                      size="small"
                      name={`custom_flags_values.${index}.value`}
                      label={field.name} // This is MountFlag, so field.name is the flag name
                      control={control}
                      required
                      fullWidth
                      disabled={props.readOnlyView}
                      variant="outlined"
                      rules={{
                        required: `Value for ${field.name} is required.`,
                        pattern: {
                          value: new RegExp(
                            field.value_validation_regex || ".*",
                          ),
                          message: `Invalid value for ${field.name}. ${field.value_description}`,
                        },
                      }}
                      slotProps={{ inputLabel: { shrink: true } }}
                      helperText={field.value_description}
                    />
                  </Grid>
                ))}
                <Grid size={{ xs: 12 }}>
                  <SwitchElement
                    switchProps={{
                      size: "small",
                    }}
                    slotProps={{
                      typography: {
                        sx: { fontSize: "0.875rem" },
                      },
                    }}
                    name="is_to_mount_at_startup"
                    label="Automatic mount"
                    control={control}
                    disabled={props.readOnlyView}
                  />
                </Grid>
              </Grid>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          {props.readOnlyView ? (
            <Button onClick={handleCancel} color="secondary" variant="outlined">
              Close
            </Button>
          ) : (
            <>
              <Button
                onClick={handleCancel}
                color="secondary"
                variant="outlined"
              >
                Cancel
              </Button>
              <Button
                type="submit"
                disabled={formState.isSubmitting || haNotSupported}
                variant="outlined"
                color="success"
              >
                Mount
              </Button>
            </>
          )}
        </DialogActions>
      </FormContainer>
    </Dialog>
  );
}
