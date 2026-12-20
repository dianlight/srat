/* eslint-disable */
import AddIcon from "@mui/icons-material/Add";
import {
  Alert,
  Box,
  IconButton,
  Paper,
  Stack,
  Tooltip,
  Typography,
} from "@mui/material";
import { useConfirm } from "material-ui-confirm";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { toast } from "react-toastify";

import { PreviewDialog } from "../../components/PreviewDialog";
import { ResizableSplitView } from "../../components/ResizableSplitView";
import { useShare } from "../../hooks/shareHook";
import { useLabFeatures } from "../../hooks/useLabFeatures";
import { useVolume } from "../../hooks/volumeHook";
import { addMessage } from "../../store/errorSlice";
import { type LocationState, TabIDs } from "../../store/locationState";
import {
  type SharedResource,
  Usage,
  useDeleteApiShareByShareNameMutation,
  usePostApiShareMutation,
  usePutApiShareByShareNameDisableMutation,
  usePutApiShareByShareNameMutation,
} from "../../store/sratApi";
import { useAppDispatch } from "../../store/store";
import { useGetServerEventsQuery } from "../../store/wsApi";
import { TourEvents, TourEventTypes } from "../../utils/TourEvents";
import { ShareDetailsPanel, ShareEditForm, SharesTreeView } from "./components";
import { ShareEditDialog } from "./ShareEditDialog";
import type { ShareEditProps } from "./types";
import { getPathBaseName, sanitizeAndUppercaseShareName } from "./utils";

export function getTourTargetShare(
  shares?: SharedResource[] | Record<string, SharedResource>,
): [string, SharedResource] | undefined {
  if (!shares) return undefined;

  return Object.entries(shares).find(([, share]) => Boolean(share?.name));
}

export function Shares() {
  const { data: evdata } = useGetServerEventsQuery();
  const dispatch = useAppDispatch();
  const location = useLocation();
  const navigate = useNavigate();
  const { shares, isLoading } = useShare();
  const { disks: volumes, isLoading: vlLoading } = useVolume();
  // Share subfolders (issue #184) let an already shared volume carry more shares.
  const { isAvailable: isLabFeatureAvailable } = useLabFeatures();
  const subfoldersAvailable = isLabFeatureAvailable("share_subfolders");
  const [selectedShareKey, setSelectedShareKey] = useState<string | undefined>(
    () => localStorage.getItem("shares.selectedShareKey") || undefined,
  );
  const [selectedShare, setSelectedShare] = useState<SharedResource | null>(
    null,
  );
  const [expandedGroups, setExpandedGroups] = useState<string[]>(() => {
    try {
      const savedExpanded = localStorage.getItem("shares.expandedGroups");
      if (savedExpanded) {
        const parsed = JSON.parse(savedExpanded);
        if (Array.isArray(parsed)) return parsed as string[];
      }
    } catch {}
    return [];
  });
  const [showPreview, setShowPreview] = useState<boolean>(false);
  const [showEdit, setShowEdit] = useState<boolean>(false);
  const [shareEditError, setShareEditError] = useState<string | null>(null);
  const [initialNewShareData, setInitialNewShareData] = useState<
    ShareEditProps | undefined
  >(undefined);
  const confirm = useConfirm();
  const [updateShare, _updateShareResult] = usePutApiShareByShareNameMutation();
  const [disableShare, _updateDisableShareResult] =
    usePutApiShareByShareNameDisableMutation();
  const [deleteShare, _updateDeleteShareResult] =
    useDeleteApiShareByShareNameMutation();
  const [createShare, _createShareResult] = usePostApiShareMutation();

  // Calculate if a new share can be created
  const canCreateNewShare = useMemo(() => {
    if (vlLoading || isLoading || !volumes || !shares) {
      return false; // Disable if data is loading or not available
    }

    // Mirror the create dialog's Volume options (ShareEditForm): skip system
    // partitions backed by host mounts and paths that already host a share,
    // so the button is only enabled when a share can actually be created
    // (issue #1162 — e.g. protection mode leaves no selectable volume).
    const sharedPaths = new Set(
      Object.values(shares)
        .map((share) => share?.mount_point_data?.path)
        .filter((path): path is string => Boolean(path)),
    );

    for (const disk of volumes) {
      const partitions = Object.values(disk.partitions || {});
      if (partitions.length > 0) {
        for (const partition of partitions) {
          if (
            partition?.system &&
            partition?.host_mount_point_data &&
            Object.values(partition.host_mount_point_data).length > 0
          ) {
            continue;
          }
          const mpds = Object.values(partition.mount_point_data || {});
          for (const mpd of mpds) {
            if (
              mpd?.is_mounted &&
              mpd.path &&
              mpd.root &&
              (subfoldersAvailable || !sharedPaths.has(mpd.path))
            ) {
              return true; // Found a selectable, unshared, mounted mount point
            }
          }
        }
      }
    }
    return false; // No suitable mount points found
  }, [volumes, shares, vlLoading, isLoading, subfoldersAvailable]);

  // Persist selection and expanded groups to localStorage
  useEffect(() => {
    try {
      if (selectedShareKey) {
        localStorage.setItem("shares.selectedShareKey", selectedShareKey);
      } else {
        localStorage.removeItem("shares.selectedShareKey");
      }
    } catch (err) {
      console.warn("Could not persist selectedShareKey", err);
    }
  }, [selectedShareKey]);

  useEffect(() => {
    try {
      if (expandedGroups.length > 0) {
        localStorage.setItem(
          "shares.expandedGroups",
          JSON.stringify(expandedGroups),
        );
      } else {
        localStorage.removeItem("shares.expandedGroups");
      }
    } catch (err) {
      console.warn("Could not persist expandedGroups", err);
    }
  }, [expandedGroups]);

  // When shares data is available and there's a selectedShareKey (restored or new), find and select it so details show
  useEffect(() => {
    if (!shares || Object.keys(shares).length === 0) return;
    if (!selectedShareKey) return;

    // Try to locate the share corresponding to selectedShareKey
    const shareEntry = Object.entries(shares).find(
      ([key, _]) => key === selectedShareKey,
    );

    if (shareEntry) {
      const [_key, shareData] = shareEntry;
      setSelectedShare(shareData);

      // Ensure the containing group is expanded
      const usageGroup = shareData.usage || Usage.None;
      const groupId = `group-${usageGroup}`;
      setExpandedGroups((prev) => {
        if (prev.includes(groupId)) return prev;
        return [...prev, groupId];
      });
    } else {
      // If share not found, clear selection and remove from localStorage
      setSelectedShare(null);
      setSelectedShareKey(undefined);
    }
  }, [shares, selectedShareKey]);

  // Effect to handle navigation state for opening a specific share dialog
  useEffect(() => {
    const state = location.state as LocationState | undefined;
    const shareNameFromState = state?.shareName;
    const newShareDataFromState = state?.newShareData;

    // Check if we have a share name from state and shares data is loaded
    if (shareNameFromState && shares) {
      // Logic for opening an existing share for editing
      const shareEntry = Object.entries(shares).find(
        ([_key, value]) => value.name === shareNameFromState,
      );

      if (shareEntry) {
        // Found the share, set selected and show edit dialog
        const [shareKey, shareData] = shareEntry;
        setSelectedShareKey(shareKey);
        setSelectedShare(shareData);
        setInitialNewShareData(undefined); // Ensure no new share prefill
        setShowEdit(true);
        // Clear the state from history to prevent reopening on refresh/re-render
        navigate(location.pathname, { replace: true, state: {} });
      }
    } else if (newShareDataFromState) {
      let suggestedName = "";
      if (newShareDataFromState.path) {
        const baseName = getPathBaseName(newShareDataFromState.path);
        if (baseName) {
          // Only proceed if basename is not empty
          suggestedName = sanitizeAndUppercaseShareName(baseName);
        }
      }
      // Logic for opening a new share dialog with preselection
      const prefilledData: ShareEditProps = {
        org_name: "", // Signals a new share
        name: suggestedName, // Generated from path basename and normalized
        mount_point_data: newShareDataFromState,
        // Default values for users, ro_users, timemachine, usage will be set by ShareEditForm's reset
      };
      setInitialNewShareData(prefilledData);
      setSelectedShareKey(undefined); // No existing share selected
      setSelectedShare(null);
      setShowEdit(true);
      // Clear the state from history
      navigate(location.pathname, { replace: true, state: {} });
    }
    // Dependencies: shares data and location.state
  }, [shares, location.state, navigate, location.pathname]);

  const handleShareSelect = useCallback(
    (shareKey: string, share: SharedResource) => {
      setSelectedShareKey(shareKey);
      setSelectedShare(share);
      setShowEdit(false); // Reset edit mode when selecting a new share

      // Ensure the containing group is expanded and persisted
      const usageGroup = share.usage || Usage.None;
      const groupId = `group-${usageGroup}`;
      setExpandedGroups((prev) => {
        if (prev.includes(groupId)) return prev;
        return [...prev, groupId];
      });
    },
    [],
  );

  const handleViewVolumeSettings = (share: SharedResource) => {
    if (share.mount_point_data?.path) {
      navigate("/", {
        state: {
          tabId: TabIDs.VOLUMES,
          mountPathToView: share.mount_point_data.path,
        } as LocationState,
      });
    }
  };

  function onSubmitDeleteShare(shareName: string, shareData: SharedResource) {
    if (process.env.NODE_ENV !== "production")
      console.debug("Delete", shareName, shareData);
    if (!shareName || !shareData) return;
    confirm({
      title: `Delete ${shareData?.name}?`,
      description:
        "This action cannot be undone. Are you sure you want to delete this share?",
      acknowledgement:
        "I understand that deleting the share will remove it permanently.",
    }).then(({ confirmed, reason }) => {
      if (confirmed) {
        deleteShare({ shareName: encodeURIComponent(shareName) })
          .unwrap()
          .then(() => {
            // Clear selection if deleted share was selected
            if (selectedShareKey && selectedShare?.name === shareData.name) {
              setSelectedShareKey(undefined);
              setSelectedShare(null);
              setShowEdit(false);
            }
          })
          .catch((err) => {
            dispatch(addMessage(JSON.stringify(err)));
          });
      } else if (reason === "cancel") {
        if (process.env.NODE_ENV !== "production") console.debug("cancel");
      }
    });
  }

  async function onSubmitEditShare(data: ShareEditProps) {
    if (process.env.NODE_ENV !== "production")
      console.debug("Edit Share", data, selectedShare);
    if (!data) return;
    if (data.disabled) {
      try {
        await disableShare({
          shareName: encodeURIComponent(data.org_name || data.name || ""),
        }).unwrap();
        toast.info(`Share ${data.name} disabled successfully.`);
        // Update local state with new data
        if (selectedShareKey) {
          setSelectedShare((prev) =>
            prev ? { ...prev, disabled: true } : prev,
          );
        }
      } catch (err) {
        dispatch(addMessage(JSON.stringify(err)));
        throw err;
      }
      return;
    }

    if (!data.name || !data.mount_point_data?.path) {
      dispatch(addMessage("Unable to save share!"));
      throw new Error("Unable to save share!");
    }

    // Save Data
    if (data.org_name !== "" && data.org_name !== undefined) {
      // Existing share being updated
      try {
        const res = await updateShare({
          shareName: encodeURIComponent(data.org_name),
          sharedResourcePostData: data,
        }).unwrap();
        toast.info(
          `Share ${(res as SharedResource).name} modified successfully.`,
        );
        // Update local state with new data
        if (selectedShareKey) {
          setSelectedShare(res as SharedResource);
        }
      } catch (err) {
        dispatch(addMessage(JSON.stringify(err)));
        throw err;
      }
    } else {
      // New share being created
      try {
        const res = await createShare({
          sharedResourcePostData: data,
        }).unwrap();
        toast.info(
          `Share ${
            (res as SharedResource).name || data.name
          } created successfully.`,
        );
        setSelectedShareKey(undefined);
        setSelectedShare(null);
        setShowEdit(false);
        setInitialNewShareData(undefined);
      } catch (err) {
        dispatch(addMessage(JSON.stringify(err)));
        throw err;
      }
    }
  }

  useEffect(() => {
    const selectTourShare = () => {
      const targetShare = getTourTargetShare(shares);
      if (!targetShare) return;

      const [shareKey, shareData] = targetShare;
      handleShareSelect(shareKey, shareData);
    };

    const disposeSharesStep3 = TourEvents.on(
      TourEventTypes.SHARES_STEP_3,
      selectTourShare,
    );
    const disposeSharesStep4 = TourEvents.on(
      TourEventTypes.SHARES_STEP_4,
      selectTourShare,
    );

    return () => {
      disposeSharesStep3();
      disposeSharesStep4();
    };
  }, [shares, handleShareSelect]);

  return (
    <>
      <PreviewDialog
        title={selectedShare?.name || ""}
        objectToDisplay={selectedShare}
        open={showPreview}
        onClose={() => {
          setSelectedShareKey(undefined);
          setSelectedShare(null);
          setShowPreview(false);
        }}
      />
      <ShareEditDialog
        objectToEdit={
          selectedShare && selectedShareKey
            ? { ...selectedShare, org_name: selectedShare.name || "" } // For editing existing share
            : initialNewShareData // For new share, potentially with prefilled data from Volumes
        }
        open={showEdit && !selectedShareKey} // Only show dialog for new shares without tree selection
        shares={shares ? Object.values(shares) : undefined} // Pass the shares data to the dialog
        onSave={onSubmitEditShare}
        onClose={() => {
          setShowEdit(false);
          setInitialNewShareData(undefined); // Clear prefill data after dialog closes
        }}
        onDeleteSubmit={onSubmitDeleteShare}
      />
      {/* Main Layout */}
      <ResizableSplitView
        storageKey="shares.leftPanelPct"
        containerProps={{
          "data-tutor": `reactour__tab${TabIDs.SHARES}__step0`,
        }}
        leftPanel={
          <Paper
            sx={{ height: "100%", p: 1 }}
            data-tutor={`reactour__tab${TabIDs.SHARES}__step3`}
          >
            <Stack
              direction="row"
              sx={{
                justifyContent: "space-between",
                alignItems: "center",
                mb: 2,
                px: 2,
              }}
            >
              <Typography variant="h6">Shares</Typography>
              <Tooltip
                title={
                  evdata?.hello?.read_only
                    ? "Cannot create share in read-only mode"
                    : !canCreateNewShare
                      ? "No unshared mount points available to create a new share."
                      : "Create new share"
                }
                data-tutor={`reactour__tab${TabIDs.SHARES}__step2`}
              >
                <span>
                  <IconButton
                    id="create_new_share"
                    color="primary"
                    aria-label={
                      evdata?.hello?.read_only
                        ? "Cannot create share in read-only mode"
                        : !canCreateNewShare
                          ? "No unshared mount points available to create a new share."
                          : "Create new share"
                    }
                    size="small"
                    onClick={() => {
                      if (!evdata?.hello?.read_only && canCreateNewShare) {
                        setSelectedShareKey(undefined);
                        setSelectedShare(null);
                        setShowEdit(true);
                        setInitialNewShareData(undefined);
                      }
                    }}
                    disabled={evdata?.hello?.read_only || !canCreateNewShare}
                  >
                    <AddIcon />
                  </IconButton>
                </span>
              </Tooltip>
            </Stack>
            <SharesTreeView
              shares={shares}
              selectedShareKey={selectedShareKey}
              onShareSelect={handleShareSelect}
              onViewVolumeSettings={handleViewVolumeSettings}
              protectedMode={evdata?.hello?.protected_mode === true}
              readOnly={evdata?.hello?.read_only === true}
              expandedItems={expandedGroups}
              onExpandedItemsChange={setExpandedGroups}
            />
          </Paper>
        }
        rightPanel={
          <Paper sx={{ height: "100%", overflow: "hidden" }}>
            {selectedShare && selectedShareKey ? (
              <ShareDetailsPanel
                share={selectedShare}
                shareKey={selectedShareKey}
                onEdit={onSubmitEditShare}
                onDelete={onSubmitDeleteShare}
                onEditClick={() => setShowEdit(true)}
                onCancelEdit={() => setShowEdit(false)}
                isEditing={showEdit}
              >
                {/* Embedded Edit Form */}
                {shareEditError && (
                  <Alert severity="error" sx={{ m: 2 }}>
                    {shareEditError}
                  </Alert>
                )}
                <ShareEditForm
                  shareData={{
                    ...selectedShare,
                    org_name: selectedShare.name || "",
                  }}
                  shares={shares}
                  onSubmit={async (data) => {
                    setShareEditError(null);
                    try {
                      await onSubmitEditShare(data);
                      setShowEdit(false);
                    } catch (err: any) {
                      const message =
                        err?.data?.detail ||
                        err?.data?.title ||
                        err?.message ||
                        "Failed to save share.";
                      setShareEditError(message);
                    }
                  }}
                  onDelete={onSubmitDeleteShare}
                  disabled={evdata?.hello?.read_only === true}
                />
              </ShareDetailsPanel>
            ) : (
              <Box
                sx={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "center",
                  height: "100%",
                  color: "text.secondary",
                }}
              >
                <Typography variant="h6">
                  Select a share from the tree to view details
                </Typography>
              </Box>
            )}
          </Paper>
        }
      />
    </>
  );
}
