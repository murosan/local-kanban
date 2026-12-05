import type React from "react";
import { useCallback, useEffect, useRef, useState } from "react";
import { CardModal } from "./components/CardModal";
import { ColumnManagerModal } from "./components/ColumnManagerModal";
import { CreateCardModal } from "./components/CreateCardModal";
import { DuplicateCardModal } from "./components/DuplicateCardModal";
import { Header } from "./components/Header";
import { KanbanBoard } from "./components/KanbanBoard";
import { ThemeModal } from "./components/ThemeModal";
import {
	ToastContainer,
	type ToastMessage,
	type ToastType,
} from "./components/Toast";
import { useI18n } from "./i18n/useI18n";
import {
	createCard,
	deleteCard,
	duplicateCard,
	fetchBoardConfig,
	fetchCardById,
	fetchCards,
	fetchTags,
	rebuildCache,
	saveBoardConfig,
	updateCard,
} from "./services/api";
import type {
	BoardConfig,
	BoardLane,
	Card,
	Column,
	ColumnSettings,
	CustomFieldDef,
	SubcardRef,
	ThemeConfig,
} from "./types/card";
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
	const [cards, setCards] = useState<Card[]>([]);
	const [availableTags, setAvailableTags] = useState<string[]>([]);
	const [searchQuery, setSearchQuery] = useState("");
	const [debouncedQuery, setDebouncedQuery] = useState("");
	const [isSyncing, setIsSyncing] = useState(false);
	const [isRebuilding, setIsRebuilding] = useState(false);
	const [toasts, setToasts] = useState<ToastMessage[]>([]);

	// Modal States
	const [isCreateModalOpen, setIsCreateModalOpen] = useState(false);
	const [isCardModalOpen, setIsCardModalOpen] = useState(false);
	const [isThemeModalOpen, setIsThemeModalOpen] = useState(false);
	const [isColumnModalOpen, setIsColumnModalOpen] = useState(false);
	const [duplicateTarget, setDuplicateTarget] = useState<{
		card: Card;
		openAfterDuplicate: boolean;
	} | null>(null);

	const [selectedCard, setSelectedCard] = useState<Card | null>(null);
	const [initialColumnId, setInitialColumnId] = useState<string>("");
	const loadRequestIdRef = useRef(0);
	const cardResolveRequestIdRef = useRef(0);
	const hasResolvedInitialRouteRef = useRef(false);
	const cardsRef = useRef<Card[]>([]);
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
			const [cfg, cardList, tagList] = await Promise.all([
				fetchBoardConfig(),
				fetchCards(debouncedQuery),
				fetchTags(),
			]);
			if (requestId !== loadRequestIdRef.current) {
				return;
			}
			configSaveVersionRef.current++;
			configRef.current = cfg;
			lastCommittedConfigRef.current = cfg;
			const nextCards = cardList || [];
			cardsRef.current = nextCards;
			setConfig(cfg);
			setCards(nextCards);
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
		(card: Card, options?: { syncUrl?: boolean; replace?: boolean }) => {
			cardResolveRequestIdRef.current++;
			setSelectedCard(card);
			setIsCardModalOpen(true);
			if (options?.syncUrl !== false) {
				navigateToCard(card.id, { replace: options?.replace });
			}
		},
		[],
	);

	const closeCardModal = useCallback(
		(options?: { syncUrl?: boolean; replace?: boolean }) => {
			cardResolveRequestIdRef.current++;
			setIsCardModalOpen(false);
			setSelectedCard(null);
			if (options?.syncUrl !== false) {
				navigateToBoard({ replace: options?.replace });
			}
		},
		[],
	);

	const openCardByIdFromUrl = useCallback(
		async (cardId: string) => {
			const requestId = ++cardResolveRequestIdRef.current;
			const cached = cardsRef.current.find((item) => item.id === cardId);
			if (cached) {
				setSelectedCard(cached);
				setIsCardModalOpen(true);
				return;
			}
			try {
				const fetched = await fetchCardById(cardId);
				if (requestId !== cardResolveRequestIdRef.current) {
					return;
				}
				setSelectedCard(fetched);
				setIsCardModalOpen(true);
			} catch (err) {
				if (requestId !== cardResolveRequestIdRef.current) {
					return;
				}
				console.error("Failed to open card from URL:", err);
				setIsCardModalOpen(false);
				setSelectedCard(null);
				navigateToBoard({ replace: true });
				addToast(t("common.cardNotFound"), "error");
			}
		},
		[addToast, t],
	);

	// Resolve card ID from initial URL once board config/cards are loaded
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
			isCardModalOpen ? selectedCard?.title : null,
		);
	}, [isCardModalOpen, selectedCard?.title]);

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

	const handleCreateCard = async (data: {
		title: string;
		column_id: string;
	}) => {
		try {
			const createdCard = await createCard({
				title: data.title,
				column_id: data.column_id,
			});
			addToast(t("common.created"), "success");
			await loadData();
			setIsCreateModalOpen(false);
			openCard(createdCard);
		} catch (err) {
			console.error("Error creating card:", err);
			addToast(t("common.createFailed"), "error");
			throw err;
		}
	};

	const handleCardClick = (card: Card) => {
		openCard(card);
	};

	const handleSaveCard = async (
		cardData: Partial<Card>,
		options?: { silent?: boolean },
	) => {
		const defaultColumnId = getDefaultActiveColumnId(config?.columns ?? []);
		try {
			if (cardData.id) {
				const updatedCard = await updateCard(cardData.id, cardData);
				setSelectedCard((prev) =>
					prev && prev.id === updatedCard.id ? updatedCard : prev,
				);
				if (!options?.silent) {
					addToast(t("common.saved"), "success");
				}
			} else {
				await createCard({
					title: cardData.title || t("common.untitled"),
					column_id: cardData.column_id || defaultColumnId,
					tags: cardData.tags,
					custom_fields: cardData.custom_fields,
					content: cardData.content,
				});
				if (!options?.silent) {
					addToast(t("common.created"), "success");
				}
			}
			await loadData();
		} catch (err) {
			console.error("Error saving card:", err);
			if (!options?.silent) {
				addToast(t("common.saveFailed"), "error");
			}
			throw err;
		}
	};

	const handleSubcardToggle = async (subcard: Card) => {
		const parentCard = cards.find(
			(t) =>
				t.subcard_details?.some((s) => s.id === subcard.id) ||
				t.subcards?.some((s) => s.id === subcard.id) ||
				(subcard.parent_id && t.id === subcard.parent_id),
		);
		if (!parentCard) return;

		const existingSubRefs: SubcardRef[] =
			parentCard.subcards && parentCard.subcards.length > 0
				? [...parentCard.subcards]
				: (parentCard.subcard_details || []).map((s) => ({
						id: s.id,
						completed: Boolean(s.completed),
					}));

		const targetRef = existingSubRefs.find((s) => s.id === subcard.id);
		let newSubcards: SubcardRef[];
		if (targetRef) {
			newSubcards = existingSubRefs.map((s) =>
				s.id === subcard.id ? { ...s, completed: !s.completed } : s,
			);
		} else {
			newSubcards = [...existingSubRefs, { id: subcard.id, completed: true }];
		}

		try {
			await updateCard(parentCard.id, { subcards: newSubcards });
			await loadData();
		} catch (err) {
			console.error("Failed to toggle subcard:", err);
			addToast(t("common.subcardUpdateFailed"), "error");
		}
	};

	const handleAddSubcard = async (parentId: string, title: string) => {
		try {
			await createCard({
				parent_id: parentId,
				title,
				column_id: "",
			});
			addToast(t("common.created"), "success");
			await loadData();
		} catch (err) {
			console.error("Failed to create subcard:", err);
			addToast(t("common.subcardCreateFailed"), "error");
		}
	};

	const handleChecklistItemToggle = async (
		card: Card,
		fieldId: string,
		itemId: string,
	) => {
		if (!card.custom_fields) return;
		const newCustomFields = card.custom_fields.map((cf) => {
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
		setCards((prev) =>
			prev.map((t) =>
				t.id === card.id ? { ...t, custom_fields: newCustomFields } : t,
			),
		);

		try {
			await updateCard(card.id, { custom_fields: newCustomFields });
			await loadData();
		} catch (err) {
			console.error("Failed to toggle checklist item:", err);
			addToast(t("common.checklistUpdateFailed"), "error");
			await loadData();
		}
	};

	const handleOpenDuplicateModal = (
		card: Card,
		options?: { openAfterDuplicate?: boolean },
	) => {
		setDuplicateTarget({
			card,
			openAfterDuplicate: Boolean(options?.openAfterDuplicate),
		});
	};

	const handleDuplicateCard = async (
		card: Card,
		payload: { title: string; column_id: string },
	): Promise<boolean> => {
		const shouldOpenAfterDuplicate = Boolean(
			duplicateTarget?.openAfterDuplicate,
		);
		try {
			const duplicated = await duplicateCard(card.id, {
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
			console.error("Error duplicating card:", err);
			addToast(
				t("common.duplicateFailed") || "Failed to duplicate card",
				"error",
			);
			return false;
		}
	};

	const handleDeleteCard = async (id: string) => {
		try {
			await deleteCard(id);
			addToast(t("common.deleted"), "info");
			await loadData();
		} catch (err) {
			console.error("Error deleting card:", err);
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

			// Reassign orphan cards across ALL cards (including hidden/archived columns and when search is active)
			const allCurrentCards = await fetchCards(undefined, {
				includeHidden: true,
				includeArchived: true,
			});
			const orphanCards = allCurrentCards.filter(
				(t) => t.column_id && !validColumnIds.has(t.column_id),
			);
			for (const t of orphanCards) {
				try {
					await updateCard(t.id, {
						column_id: fallbackColumnId,
					});
				} catch (err) {
					console.error(`Failed to reassign card ${t.id}:`, err);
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
					cards={cards}
					hasActiveSearch={debouncedQuery.trim().length > 0}
					onCardUpdated={loadData}
					onCardsChange={setCards}
					onCardClick={handleCardClick}
					onSubcardToggle={handleSubcardToggle}
					onAddSubcard={handleAddSubcard}
					onChecklistItemToggle={handleChecklistItemToggle}
					onDuplicateCard={(card) => handleOpenDuplicateModal(card)}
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
				<CreateCardModal
					isOpen={isCreateModalOpen}
					columns={config.columns}
					initialColumnId={initialColumnId}
					onClose={() => setIsCreateModalOpen(false)}
					onSave={handleCreateCard}
				/>
			)}

			{/* Detail / Edit Modal */}
			{isCardModalOpen && (
				<CardModal
					isOpen={isCardModalOpen}
					card={selectedCard}
					columns={config.columns}
					initialColumnId={initialColumnId}
					customFields={config.custom_fields}
					availableTags={availableTags}
					allCards={cards}
					onClose={() => closeCardModal()}
					onSave={handleSaveCard}
					onRefresh={loadData}
					onDuplicate={(card) =>
						handleOpenDuplicateModal(card, { openAfterDuplicate: true })
					}
					onDelete={handleDeleteCard}
					onOpenCard={(card) => openCard(card)}
				/>
			)}

			{/* Duplicate Card Modal */}
			{duplicateTarget && (
				<DuplicateCardModal
					isOpen={true}
					card={duplicateTarget.card}
					columns={config.columns}
					onClose={() => setDuplicateTarget(null)}
					onDuplicate={handleDuplicateCard}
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
