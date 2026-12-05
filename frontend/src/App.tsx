import type React from "react";
import { useCallback, useEffect, useRef, useState } from "react";
import { ColumnManagerModal } from "./components/ColumnManagerModal";
import { CreateTaskModal } from "./components/CreateTaskModal";
import { DuplicateTaskModal } from "./components/DuplicateTaskModal";
import { Header } from "./components/Header";
import { KanbanBoard } from "./components/KanbanBoard";
import { TaskModal } from "./components/TaskModal";
import { ThemeModal } from "./components/ThemeModal";
import {
	ToastContainer,
	type ToastMessage,
	type ToastType,
} from "./components/Toast";
import { useI18n } from "./i18n/useI18n";
import {
	createTask,
	deleteTask,
	duplicateTask,
	fetchBoardConfig,
	fetchTags,
	fetchTaskById,
	fetchTasks,
	rebuildCache,
	saveBoardConfig,
	updateTask,
} from "./services/api";
import type {
	BoardConfig,
	BoardLane,
	Column,
	ColumnSettings,
	CustomFieldDef,
	SubtaskRef,
	Task,
	ThemeConfig,
} from "./types/task";
import {
	archiveColumnInConfig,
	moveColumnInLaneByOffset,
	moveLaneByOffset,
	normalizeBoardLanes,
	reorderColumnInLaneById,
	reorderLanesById,
	stackColumnIntoAdjacentLane,
	syncColumnOrderFromLanes,
	unstackColumn,
} from "./utils/boardLayout";
import {
	formatDocumentTitle,
	navigateToBoard,
	navigateToCard,
	parseCardIdFromPathname,
} from "./utils/cardRoute";
import { normalizeChecklistItems } from "./utils/checklistField";
import {
	getDefaultActiveColumnId,
	updateColumnSettings,
} from "./utils/columnSettings";
import { applyThemeToDocumentRoot } from "./utils/customTheme";

export const App: React.FC = () => {
	const { language, t } = useI18n();
	const [config, setConfig] = useState<BoardConfig | null>(null);
	const [tasks, setTasks] = useState<Task[]>([]);
	const [availableTags, setAvailableTags] = useState<string[]>([]);
	const [searchQuery, setSearchQuery] = useState("");
	const [debouncedQuery, setDebouncedQuery] = useState("");
	const [isSyncing, setIsSyncing] = useState(false);
	const [isRebuilding, setIsRebuilding] = useState(false);
	const [toasts, setToasts] = useState<ToastMessage[]>([]);

	// Modal States
	const [isCreateModalOpen, setIsCreateModalOpen] = useState(false);
	const [isTaskModalOpen, setIsTaskModalOpen] = useState(false);
	const [isThemeModalOpen, setIsThemeModalOpen] = useState(false);
	const [isColumnModalOpen, setIsColumnModalOpen] = useState(false);
	const [duplicateTarget, setDuplicateTarget] = useState<{
		task: Task;
		openAfterDuplicate: boolean;
	} | null>(null);

	const [selectedTask, setSelectedTask] = useState<Task | null>(null);
	const [initialColumnId, setInitialColumnId] = useState<string>("");
	const loadRequestIdRef = useRef(0);
	const cardResolveRequestIdRef = useRef(0);
	const hasResolvedInitialRouteRef = useRef(false);
	const tasksRef = useRef<Task[]>([]);
	const configRef = useRef<BoardConfig | null>(null);
	const lastCommittedConfigRef = useRef<BoardConfig | null>(null);
	const configSaveVersionRef = useRef(0);

	const addToast = useCallback((message: string, type: ToastType = "info") => {
		const id = Date.now().toString() + Math.random().toString(36).slice(2, 6);
		setToasts((prev) => [...prev, { id, message, type }]);
	}, []);

	const dismissToast = useCallback((id: string) => {
		setToasts((prev) => prev.filter((t) => t.id !== id));
	}, []);

	const applyTheme = useCallback((theme?: ThemeConfig) => {
		applyThemeToDocumentRoot(document.documentElement, theme);
	}, []);

	const loadData = useCallback(async () => {
		const requestId = ++loadRequestIdRef.current;
		setIsSyncing(true);
		try {
			const [cfg, taskList, tagList] = await Promise.all([
				fetchBoardConfig(),
				fetchTasks(debouncedQuery),
				fetchTags(),
			]);
			if (requestId !== loadRequestIdRef.current) {
				return;
			}
			configSaveVersionRef.current++;
			configRef.current = cfg;
			lastCommittedConfigRef.current = cfg;
			const nextTasks = taskList || [];
			tasksRef.current = nextTasks;
			setConfig(cfg);
			setTasks(nextTasks);
			setAvailableTags(tagList || []);

			if (cfg.theme?.name) {
				applyTheme(cfg.theme);
				localStorage.setItem("localkanban_theme", JSON.stringify(cfg.theme));
			} else {
				const storedTheme = localStorage.getItem("localkanban_theme");
				if (storedTheme) {
					try {
						const parsedTheme = JSON.parse(storedTheme);
						applyTheme(parsedTheme);
					} catch {
						// ignore
					}
				}
			}
		} catch (err) {
			if (requestId !== loadRequestIdRef.current) {
				return;
			}
			console.error("Error fetching kanban data:", err);
			addToast(t("common.error") || "Failed to load data from server", "error");
		} finally {
			if (requestId === loadRequestIdRef.current) {
				setIsSyncing(false);
			}
		}
	}, [debouncedQuery, applyTheme, addToast, t]);

	// Debounce searchQuery by 300ms before firing API call
	useEffect(() => {
		const timer = setTimeout(() => {
			setDebouncedQuery(searchQuery);
		}, 300);
		return () => clearTimeout(timer);
	}, [searchQuery]);

	// Initial load & debounced search query change effect
	useEffect(() => {
		(async () => {
			await loadData();
		})();
	}, [loadData]);

	// Window Focus Sync Mechanism (Spec 4.2)
	useEffect(() => {
		const handleFocus = () => {
			loadData();
		};
		window.addEventListener("focus", handleFocus);
		return () => {
			window.removeEventListener("focus", handleFocus);
		};
	}, [loadData]);

	const openCard = useCallback(
		(task: Task, options?: { syncUrl?: boolean; replace?: boolean }) => {
			cardResolveRequestIdRef.current++;
			setSelectedTask(task);
			setIsTaskModalOpen(true);
			if (options?.syncUrl !== false) {
				navigateToCard(task.id, { replace: options?.replace });
			}
		},
		[],
	);

	const closeCardModal = useCallback(
		(options?: { syncUrl?: boolean; replace?: boolean }) => {
			cardResolveRequestIdRef.current++;
			setIsTaskModalOpen(false);
			setSelectedTask(null);
			if (options?.syncUrl !== false) {
				navigateToBoard({ replace: options?.replace });
			}
		},
		[],
	);

	const openCardByIdFromUrl = useCallback(
		async (cardId: string) => {
			const requestId = ++cardResolveRequestIdRef.current;
			const cached = tasksRef.current.find((item) => item.id === cardId);
			if (cached) {
				setSelectedTask(cached);
				setIsTaskModalOpen(true);
				return;
			}
			try {
				const fetched = await fetchTaskById(cardId);
				if (requestId !== cardResolveRequestIdRef.current) {
					return;
				}
				setSelectedTask(fetched);
				setIsTaskModalOpen(true);
			} catch (err) {
				if (requestId !== cardResolveRequestIdRef.current) {
					return;
				}
				console.error("Failed to open card from URL:", err);
				setIsTaskModalOpen(false);
				setSelectedTask(null);
				navigateToBoard({ replace: true });
				addToast(t("common.cardNotFound"), "error");
			}
		},
		[addToast, t],
	);

	// Resolve card ID from initial URL once board config/tasks are loaded
	useEffect(() => {
		if (!config || hasResolvedInitialRouteRef.current) {
			return;
		}
		hasResolvedInitialRouteRef.current = true;
		const initialCardId = parseCardIdFromPathname(window.location.pathname);
		if (initialCardId) {
			void openCardByIdFromUrl(initialCardId);
		}
	}, [config, openCardByIdFromUrl]);

	// Sync modal state with browser back/forward navigation
	useEffect(() => {
		const handlePopState = () => {
			const cardId = parseCardIdFromPathname(window.location.pathname);
			if (cardId) {
				void openCardByIdFromUrl(cardId);
			} else {
				closeCardModal({ syncUrl: false });
			}
		};
		window.addEventListener("popstate", handlePopState);
		return () => {
			window.removeEventListener("popstate", handlePopState);
		};
	}, [openCardByIdFromUrl, closeCardModal]);

	// Keep document title synchronized with the currently open card
	useEffect(() => {
		document.title = formatDocumentTitle(
			isTaskModalOpen ? selectedTask?.title : null,
		);
	}, [isTaskModalOpen, selectedTask?.title]);

	const handleRebuildDb = async () => {
		setIsRebuilding(true);
		try {
			const res = await rebuildCache();
			addToast(t("common.rebuiltWithCount", { count: res.count }), "success");
			await loadData();
		} catch (err) {
			console.error("Error rebuilding database:", err);
			addToast(t("common.rebuildFailed"), "error");
		} finally {
			setIsRebuilding(false);
		}
	};

	const handleOpenNewCardModal = (columnId?: string) => {
		const defaultColumnId =
			columnId || getDefaultActiveColumnId(config?.columns ?? []);
		setInitialColumnId(defaultColumnId);
		setIsCreateModalOpen(true);
	};

	const handleCreateTask = async (data: {
		title: string;
		column_id: string;
	}) => {
		try {
			const createdTask = await createTask({
				title: data.title,
				column_id: data.column_id,
			});
			addToast(t("common.created"), "success");
			await loadData();
			setIsCreateModalOpen(false);
			openCard(createdTask);
		} catch (err) {
			console.error("Error creating task:", err);
			addToast(t("common.createFailed"), "error");
			throw err;
		}
	};

	const handleCardClick = (task: Task) => {
		openCard(task);
	};

	const handleSaveTask = async (
		taskData: Partial<Task>,
		options?: { silent?: boolean },
	) => {
		const defaultColumnId = getDefaultActiveColumnId(config?.columns ?? []);
		try {
			if (taskData.id) {
				const updatedTask = await updateTask(taskData.id, taskData);
				setSelectedTask((prev) =>
					prev && prev.id === updatedTask.id ? updatedTask : prev,
				);
				if (!options?.silent) {
					addToast(t("common.saved"), "success");
				}
			} else {
				await createTask({
					title: taskData.title || t("common.untitled"),
					column_id: taskData.column_id || defaultColumnId,
					tags: taskData.tags,
					custom_fields: taskData.custom_fields,
					content: taskData.content,
				});
				if (!options?.silent) {
					addToast(t("common.created"), "success");
				}
			}
			await loadData();
		} catch (err) {
			console.error("Error saving task:", err);
			if (!options?.silent) {
				addToast(t("common.saveFailed"), "error");
			}
			throw err;
		}
	};

	const handleSubtaskToggle = async (subtask: Task) => {
		const parentTask = tasks.find(
			(t) =>
				t.subtask_details?.some((s) => s.id === subtask.id) ||
				t.subtasks?.some((s) => s.id === subtask.id) ||
				(subtask.parent_id && t.id === subtask.parent_id),
		);
		if (!parentTask) return;

		const existingSubRefs: SubtaskRef[] =
			parentTask.subtasks && parentTask.subtasks.length > 0
				? [...parentTask.subtasks]
				: (parentTask.subtask_details || []).map((s) => ({
						id: s.id,
						completed: Boolean(s.completed),
					}));

		const targetRef = existingSubRefs.find((s) => s.id === subtask.id);
		let newSubtasks: SubtaskRef[];
		if (targetRef) {
			newSubtasks = existingSubRefs.map((s) =>
				s.id === subtask.id ? { ...s, completed: !s.completed } : s,
			);
		} else {
			newSubtasks = [...existingSubRefs, { id: subtask.id, completed: true }];
		}

		try {
			await updateTask(parentTask.id, { subtasks: newSubtasks });
			await loadData();
		} catch (err) {
			console.error("Failed to toggle subtask:", err);
			addToast(t("common.subtaskUpdateFailed"), "error");
		}
	};

	const handleAddSubtask = async (parentId: string, title: string) => {
		try {
			await createTask({
				parent_id: parentId,
				title,
				column_id: "",
			});
			addToast(t("common.created"), "success");
			await loadData();
		} catch (err) {
			console.error("Failed to create subtask:", err);
			addToast(t("common.subtaskCreateFailed"), "error");
		}
	};

	const handleChecklistItemToggle = async (
		task: Task,
		fieldId: string,
		itemId: string,
	) => {
		if (!task.custom_fields) return;
		const newCustomFields = task.custom_fields.map((cf) => {
			const match =
				cf.id === fieldId || cf.field_id === fieldId || cf.name === fieldId;
			if (match && cf.type === "checklist") {
				const resolvedFieldId = cf.id || cf.field_id || cf.name;
				const currentItems = normalizeChecklistItems(
					cf.value,
					`item-${resolvedFieldId}`,
				);
				const newItems = currentItems.map((item) =>
					item.id === itemId ? { ...item, completed: !item.completed } : item,
				);
				return { ...cf, value: newItems };
			}
			return cf;
		});

		// Optimistic UI update
		setTasks((prev) =>
			prev.map((t) =>
				t.id === task.id ? { ...t, custom_fields: newCustomFields } : t,
			),
		);

		try {
			await updateTask(task.id, { custom_fields: newCustomFields });
			await loadData();
		} catch (err) {
			console.error("Failed to toggle checklist item:", err);
			addToast(t("common.checklistUpdateFailed"), "error");
			await loadData();
		}
	};

	const handleOpenDuplicateModal = (
		task: Task,
		options?: { openAfterDuplicate?: boolean },
	) => {
		setDuplicateTarget({
			task,
			openAfterDuplicate: Boolean(options?.openAfterDuplicate),
		});
	};

	const handleDuplicateTask = async (
		task: Task,
		payload: { title: string; column_id: string },
	): Promise<boolean> => {
		const shouldOpenAfterDuplicate = Boolean(
			duplicateTarget?.openAfterDuplicate,
		);
		try {
			const duplicated = await duplicateTask(task.id, {
				title: payload.title,
				column_id: payload.column_id,
			});
			addToast(t("common.duplicated") || "Card duplicated", "success");
			await loadData();
			if (shouldOpenAfterDuplicate) {
				openCard(duplicated);
			}
			return true;
		} catch (err) {
			console.error("Error duplicating task:", err);
			addToast(
				t("common.duplicateFailed") || "Failed to duplicate card",
				"error",
			);
			return false;
		}
	};

	const handleDeleteTask = async (id: string) => {
		try {
			await deleteTask(id);
			addToast(t("common.deleted"), "info");
			await loadData();
		} catch (err) {
			console.error("Error deleting task:", err);
			addToast(t("common.deleteFailed"), "error");
		}
	};

	const handleSaveConfig = async (
		newColumns: Column[],
		newCustomFields?: CustomFieldDef[],
		newLanes?: BoardLane[],
	) => {
		if (!config || newColumns.length === 0) return;

		try {
			const validColumnIds = new Set(newColumns.map((c) => c.id));
			const fallbackColumnId =
				getDefaultActiveColumnId(newColumns) || newColumns[0].id;

			// Reassign orphan tasks across ALL tasks (including hidden/archived columns and when search is active)
			const allCurrentTasks = await fetchTasks(undefined, {
				includeHidden: true,
				includeArchived: true,
			});
			const orphanTasks = allCurrentTasks.filter(
				(t) => t.column_id && !validColumnIds.has(t.column_id),
			);
			for (const t of orphanTasks) {
				try {
					await updateTask(t.id, {
						column_id: fallbackColumnId,
					});
				} catch (err) {
					console.error(`Failed to reassign task ${t.id}:`, err);
				}
			}

			const normalizedLanes = normalizeBoardLanes(
				newColumns,
				newLanes ?? config.lanes,
			);
			const syncedColumns = syncColumnOrderFromLanes(
				newColumns,
				normalizedLanes,
			);

			const updatedConfig: BoardConfig = {
				...config,
				columns: syncedColumns,
				lanes: normalizedLanes,
				custom_fields: newCustomFields,
				language,
			};
			const saveVersion = ++configSaveVersionRef.current;
			const saved = await saveBoardConfig(updatedConfig);
			if (saveVersion === configSaveVersionRef.current) {
				configRef.current = saved;
				lastCommittedConfigRef.current = saved;
				setConfig(saved);
			}
			addToast(t("common.configSaved"), "success");
			await loadData();
		} catch (err) {
			console.error("Failed to save board config:", err);
			addToast(t("common.configSaveFailed"), "error");
		}
	};

	const commitBoardConfigOptimistically = useCallback(
		async (
			updater: (current: BoardConfig) => BoardConfig,
			options?: { toastMessage?: string; reloadAfter?: boolean },
		) => {
			const currentConfig = configRef.current;
			if (!currentConfig) return;

			const updatedConfig: BoardConfig = {
				...updater(currentConfig),
				language,
			};

			const saveVersion = ++configSaveVersionRef.current;
			configRef.current = updatedConfig;
			setConfig(updatedConfig);

			try {
				const saved = await saveBoardConfig(updatedConfig);
				if (saveVersion === configSaveVersionRef.current) {
					configRef.current = saved;
					lastCommittedConfigRef.current = saved;
					setConfig(saved);
				}
				if (options?.toastMessage) {
					addToast(options.toastMessage, "success");
				}
				if (options?.reloadAfter) {
					await loadData();
				}
			} catch (err) {
				console.error("Failed to save board config:", err);
				if (saveVersion === configSaveVersionRef.current) {
					const fallbackConfig =
						lastCommittedConfigRef.current ?? currentConfig;
					configRef.current = fallbackConfig;
					setConfig(fallbackConfig);
					addToast(t("common.configSaveFailed"), "error");
				}
			}
		},
		[language, addToast, t, loadData],
	);

	const handleUpdateColumnSettings = useCallback(
		async (columnId: string, patch: Partial<ColumnSettings>) => {
			await commitBoardConfigOptimistically((current) => ({
				...current,
				columns: updateColumnSettings(current.columns, columnId, patch),
			}));
		},
		[commitBoardConfigOptimistically],
	);

	const handleMoveLane = useCallback(
		(laneId: string, direction: "left" | "right") => {
			const delta = direction === "left" ? -1 : 1;
			void commitBoardConfigOptimistically((current) => {
				const next = moveLaneByOffset(
					current.columns,
					current.lanes,
					laneId,
					delta,
				);
				return {
					...current,
					columns: next.columns,
					lanes: next.lanes,
				};
			});
		},
		[commitBoardConfigOptimistically],
	);

	const handleReorderLanes = useCallback(
		(activeLaneId: string, overLaneId: string) => {
			void commitBoardConfigOptimistically((current) => {
				const next = reorderLanesById(
					current.columns,
					current.lanes,
					activeLaneId,
					overLaneId,
				);
				return {
					...current,
					columns: next.columns,
					lanes: next.lanes,
				};
			});
		},
		[commitBoardConfigOptimistically],
	);

	const handleMoveColumnInLane = useCallback(
		(columnId: string, direction: "up" | "down") => {
			const delta = direction === "up" ? -1 : 1;
			void commitBoardConfigOptimistically((current) => {
				const next = moveColumnInLaneByOffset(
					current.columns,
					current.lanes,
					columnId,
					delta,
				);
				return {
					...current,
					columns: next.columns,
					lanes: next.lanes,
				};
			});
		},
		[commitBoardConfigOptimistically],
	);

	const handleReorderColumnInLane = useCallback(
		(laneId: string, activeColumnId: string, overColumnId: string) => {
			void commitBoardConfigOptimistically((current) => {
				const next = reorderColumnInLaneById(
					current.columns,
					current.lanes,
					laneId,
					activeColumnId,
					overColumnId,
				);
				return {
					...current,
					columns: next.columns,
					lanes: next.lanes,
				};
			});
		},
		[commitBoardConfigOptimistically],
	);

	const handleStackColumn = useCallback(
		(columnId: string, direction: "left" | "right") => {
			void commitBoardConfigOptimistically((current) => {
				const next = stackColumnIntoAdjacentLane(
					current.columns,
					current.lanes,
					columnId,
					direction,
				);
				return {
					...current,
					columns: next.columns,
					lanes: next.lanes,
				};
			});
		},
		[commitBoardConfigOptimistically],
	);

	const handleUnstackColumn = useCallback(
		(columnId: string) => {
			void commitBoardConfigOptimistically((current) => {
				const next = unstackColumn(current.columns, current.lanes, columnId);
				return {
					...current,
					columns: next.columns,
					lanes: next.lanes,
				};
			});
		},
		[commitBoardConfigOptimistically],
	);

	const handleArchiveColumn = useCallback(
		(columnId: string) => {
			const current = configRef.current;
			const target = current?.columns.find((col) => col.id === columnId);
			if (!target) return;
			if (!confirm(t("column.archiveConfirm", { name: target.name }))) {
				return;
			}
			void commitBoardConfigOptimistically(
				(cfg) => {
					const next = archiveColumnInConfig(cfg.columns, cfg.lanes, columnId);
					return {
						...cfg,
						columns: next.columns,
						lanes: next.lanes,
					};
				},
				{
					toastMessage: t("common.columnArchived", { name: target.name }),
					reloadAfter: true,
				},
			);
		},
		[commitBoardConfigOptimistically, t],
	);

	const handleSelectTheme = async (theme: ThemeConfig) => {
		applyTheme(theme);
		localStorage.setItem("localkanban_theme", JSON.stringify(theme));
		const currentConfig = configRef.current;
		if (!currentConfig) return;
		const updatedConfig: BoardConfig = { ...currentConfig, theme, language };
		const saveVersion = ++configSaveVersionRef.current;
		try {
			const saved = await saveBoardConfig(updatedConfig);
			if (saveVersion === configSaveVersionRef.current) {
				configRef.current = saved;
				lastCommittedConfigRef.current = saved;
				setConfig(saved);
			}
			addToast(t("common.themeApplied"), "success");
		} catch (err) {
			console.error("Failed to save theme to config:", err);
		}
	};

	if (!config) {
		return (
			<div className="flex items-center justify-center min-h-screen">
				<div className="flex flex-col items-center space-y-3">
					<div className="w-8 h-8 border-4 border-blue-500 border-t-transparent rounded-full animate-spin" />
					<p className="text-sm font-medium text-slate-400">
						{t("common.loadingApp")}
					</p>
				</div>
			</div>
		);
	}

	return (
		<div className="h-screen flex flex-col transition-colors duration-300 overflow-hidden">
			{/* Toast Notification Container */}
			<ToastContainer toasts={toasts} onDismiss={dismissToast} />

			{/* Header */}
			<Header
				searchQuery={searchQuery}
				onSearchChange={setSearchQuery}
				onReload={loadData}
				onRebuildDb={handleRebuildDb}
				onOpenThemeModal={() => setIsThemeModalOpen(true)}
				onOpenColumnManagerModal={() => setIsColumnModalOpen(true)}
				isSyncing={isSyncing}
				isRebuilding={isRebuilding}
			/>

			{/* Main Kanban Board Area */}
			<main className="flex-1 w-full px-3 sm:px-4 pb-3 flex flex-col min-h-0 overflow-hidden">
				<KanbanBoard
					columns={config.columns}
					lanes={config.lanes}
					customFields={config.custom_fields}
					tasks={tasks}
					hasActiveSearch={debouncedQuery.trim().length > 0}
					onTaskUpdated={loadData}
					onTasksChange={setTasks}
					onCardClick={handleCardClick}
					onSubtaskToggle={handleSubtaskToggle}
					onAddSubtask={handleAddSubtask}
					onChecklistItemToggle={handleChecklistItemToggle}
					onDuplicateTask={(task) => handleOpenDuplicateModal(task)}
					onAddCard={(columnId) => handleOpenNewCardModal(columnId)}
					onUpdateColumnSettings={handleUpdateColumnSettings}
					onMoveLane={handleMoveLane}
					onReorderLanes={handleReorderLanes}
					onMoveColumnInLane={handleMoveColumnInLane}
					onReorderColumnInLane={handleReorderColumnInLane}
					onStackColumn={handleStackColumn}
					onUnstackColumn={handleUnstackColumn}
					onArchiveColumn={handleArchiveColumn}
				/>
			</main>

			{/* Simple Create Card Modal */}
			{isCreateModalOpen && (
				<CreateTaskModal
					isOpen={isCreateModalOpen}
					columns={config.columns}
					initialColumnId={initialColumnId}
					onClose={() => setIsCreateModalOpen(false)}
					onSave={handleCreateTask}
				/>
			)}

			{/* Detail / Edit Modal */}
			{isTaskModalOpen && (
				<TaskModal
					isOpen={isTaskModalOpen}
					task={selectedTask}
					columns={config.columns}
					initialColumnId={initialColumnId}
					customFields={config.custom_fields}
					availableTags={availableTags}
					allTasks={tasks}
					onClose={() => closeCardModal()}
					onSave={handleSaveTask}
					onRefresh={loadData}
					onDuplicate={(task) =>
						handleOpenDuplicateModal(task, { openAfterDuplicate: true })
					}
					onDelete={handleDeleteTask}
					onOpenTask={(task) => openCard(task)}
				/>
			)}

			{/* Duplicate Card Modal */}
			{duplicateTarget && (
				<DuplicateTaskModal
					isOpen={true}
					task={duplicateTarget.task}
					columns={config.columns}
					onClose={() => setDuplicateTarget(null)}
					onDuplicate={handleDuplicateTask}
				/>
			)}

			{/* Theme Selection Modal */}
			{isThemeModalOpen && (
				<ThemeModal
					isOpen={isThemeModalOpen}
					onClose={() => setIsThemeModalOpen(false)}
					currentTheme={config.theme}
					onSelectTheme={handleSelectTheme}
				/>
			)}

			{/* Board Column Configuration Modal */}
			{isColumnModalOpen && (
				<ColumnManagerModal
					isOpen={isColumnModalOpen}
					onClose={() => setIsColumnModalOpen(false)}
					columns={config.columns}
					lanes={config.lanes}
					customFields={config.custom_fields}
					onSaveConfig={handleSaveConfig}
				/>
			)}
		</div>
	);
};

export default App;
