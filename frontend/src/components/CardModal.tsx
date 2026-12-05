import {
	AlertCircle,
	AlignLeft,
	Check,
	ChevronDown,
	Clock,
	Columns,
	Copy,
	CopyPlus,
	FileText,
	Loader2,
	Maximize2,
	Minimize2,
	MoreVertical,
	Save,
	Tag,
	Trash2,
	X,
} from "lucide-react";
import type React from "react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useI18n } from "../i18n/useI18n";
import { fetchCardById } from "../services/api";
import type {
	Card,
	Column,
	CustomFieldDef,
	CustomFieldValue,
} from "../types/card";
import {
	getActiveColumns,
	getDefaultActiveColumnId,
	isColumnArchived,
} from "../utils/columnSettings";
import { copyTextToClipboard } from "../utils/copyCommand";
import { ActionMenu, type ActionMenuGroup } from "./ActionMenu";
import { CardHierarchySection } from "./cardModal/CardHierarchySection";
import { CustomFieldsSection } from "./cardModal/CustomFieldsSection";
import { parseInitialCustomFields } from "./cardModal/utils";
import { type ChangeOptions, MarkdownEditor } from "./MarkdownEditor";
import { TagInput } from "./TagInput";

interface CardModalProps {
	isOpen: boolean;
	card: Card | null; // Null means create mode
	columns?: Column[];
	initialColumnId?: string;
	customFields?: CustomFieldDef[];
	availableTags?: string[];
	onClose: () => void;
	onSave: (
		cardData: Partial<Card>,
		options?: { silent?: boolean },
	) => Promise<void>;
	onRefresh?: () => Promise<void> | void;
	onDuplicate?: (card: Card) => void;
	onDelete?: (id: string) => Promise<void>;
	onOpenCard?: (card: Card) => void;
}

interface FormState {
	title: string;
	columnId: string;
	tags: string[];
	content: string;
	customFieldsState: CustomFieldValue[];
	selectionStart?: number;
	selectionEnd?: number;
}

type SaveStatus = "saved" | "saving" | "unsaved" | "error";

const NON_TEXT_INPUT_TYPES = new Set([
	"button",
	"checkbox",
	"color",
	"file",
	"image",
	"radio",
	"range",
	"reset",
	"submit",
]);

export const CardModal: React.FC<CardModalProps> = ({
	isOpen,
	card,
	columns = [],
	initialColumnId = "",
	customFields = [],
	availableTags = [],
	onClose,
	onSave,
	onRefresh,
	onDuplicate,
	onDelete,
	onOpenCard,
}) => {
	const { t } = useI18n();
	const modalInstanceId = useId();

	const [title, setTitle] = useState(() => (card ? card.title : ""));
	const [columnId, setColumnId] = useState<string>(() =>
		card
			? card.column_id || ""
			: initialColumnId || getDefaultActiveColumnId(columns),
	);
	const activeColumns = getActiveColumns(columns).sort(
		(a, b) => (a.order ?? 0) - (b.order ?? 0),
	);
	const selectableColumns = (() => {
		if (!columnId) return activeColumns;
		const currentCol = columns.find((col) => col.id === columnId);
		if (currentCol && isColumnArchived(currentCol)) {
			return [...activeColumns, currentCol];
		}
		return activeColumns;
	})();
	const [tags, setTags] = useState<string[]>(() =>
		card?.tags ? [...card.tags] : [],
	);
	const [content, setContent] = useState(() =>
		card ? card.content || "" : "",
	);
	const [customFieldsState, setCustomFieldsState] = useState<
		CustomFieldValue[]
	>(() =>
		parseInitialCustomFields(card, customFields, t("common.defaultFieldName")),
	);

	const [saveStatus, setSaveStatus] = useState<SaveStatus>("saved");
	const [isSaving, setIsSaving] = useState(false);
	const [isDuplicating, setIsDuplicating] = useState(false);
	const [isLoadingContent, setIsLoadingContent] = useState(false);
	const [isMaximized, setIsMaximized] = useState(false);
	const [isMenuOpen, setIsMenuOpen] = useState(false);
	const [isAddFieldOpen, setIsAddFieldOpen] = useState(false);
	const [isIdCopied, setIsIdCopied] = useState(false);

	// Subcards & Parent State
	const [subcards, setSubcards] = useState<Card[]>([]);
	const [parentCard, setParentCard] = useState<Card | null>(null);
	const [parentId, setParentId] = useState<string | undefined>(
		() => card?.parent_id,
	);
	const [subcardActionTarget, setSubcardActionTarget] = useState<Card | null>(
		null,
	);
	const [isUnlinkParentModalOpen, setIsUnlinkParentModalOpen] = useState(false);
	const currentParentId = parentId !== undefined ? parentId : card?.parent_id;

	const [canUndo, setCanUndo] = useState(false);
	const [canRedo, setCanRedo] = useState(false);

	const isDraggingCustomFieldRef = useRef(false);
	const historyRef = useRef<FormState[]>([]);
	const historyIndexRef = useRef<number>(-1);
	const lastPushTimeRef = useRef<number>(0);
	const autoSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
	const copyIdTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
	const contentDirtyRef = useRef(false);
	const saveStatusRef = useRef<SaveStatus>("saved");
	const saveGenerationRef = useRef(0);
	const activeSavePromiseRef = useRef<Promise<void> | null>(null);
	const needsResaveRef = useRef(false);
	const loadedKeyRef = useRef<string | null>(null);
	const latestPropsRef = useRef({
		card,
		currentParentId,
		initialColumnId,
		columns,
		customFields,
		onSave,
		defaultFieldName: t("common.defaultFieldName"),
	});
	latestPropsRef.current = {
		card,
		currentParentId,
		initialColumnId,
		columns,
		customFields,
		onSave,
		defaultFieldName: t("common.defaultFieldName"),
	};

	const latestStateRef = useRef<FormState>({
		title,
		columnId,
		tags,
		content,
		customFieldsState,
	});

	useEffect(() => {
		latestStateRef.current = {
			title,
			columnId,
			tags,
			content,
			customFieldsState,
		};
	}, [title, columnId, tags, content, customFieldsState]);

	const updateSaveStatus = useCallback((next: SaveStatus) => {
		saveStatusRef.current = next;
		setSaveStatus(next);
	}, []);

	const reloadHierarchy = useCallback(
		async (overrideParentId?: string) => {
			if (!card) {
				setSubcards([]);
				setParentCard(null);
				return;
			}

			const effectiveParentId =
				overrideParentId !== undefined
					? overrideParentId
					: (parentId ?? card.parent_id);

			if (effectiveParentId) {
				try {
					const p = await fetchCardById(effectiveParentId);
					setParentCard(p);
				} catch (e) {
					console.error("Failed to load parent card:", e);
				}
			} else {
				setParentCard(null);
			}

			try {
				const fullCard = await fetchCardById(card.id);
				setSubcards(fullCard.subcard_details || []);
			} catch (e) {
				console.error("Failed to load subcards:", e);
			}
		},
		[card, parentId],
	);

	const resetSaveSession = useCallback(() => {
		saveGenerationRef.current++;
		needsResaveRef.current = false;
		activeSavePromiseRef.current = null;
		setIsSaving(false);
		if (autoSaveTimerRef.current) {
			clearTimeout(autoSaveTimerRef.current);
			autoSaveTimerRef.current = null;
		}
	}, []);

	const executeSave = useCallback(
		async (formStateToSave?: FormState) => {
			if (!latestPropsRef.current.card) return;
			if (formStateToSave) {
				latestStateRef.current = formStateToSave;
			}

			if (autoSaveTimerRef.current) {
				clearTimeout(autoSaveTimerRef.current);
				autoSaveTimerRef.current = null;
			}

			if (activeSavePromiseRef.current) {
				needsResaveRef.current = true;
				return activeSavePromiseRef.current;
			}

			if (!latestStateRef.current.title.trim()) {
				updateSaveStatus("error");
				return;
			}

			const gen = saveGenerationRef.current;
			let settled = false;
			const loop = (async () => {
				setIsSaving(true);
				try {
					do {
						needsResaveRef.current = false;
						const {
							card: currentCard,
							currentParentId: activeParentId,
							columns: currentColumns,
							onSave: saveCard,
						} = latestPropsRef.current;
						if (!currentCard || gen !== saveGenerationRef.current) return;

						const currentState = latestStateRef.current;
						if (!currentState.title.trim()) {
							updateSaveStatus("error");
							return;
						}

						updateSaveStatus("saving");
						try {
							await saveCard(
								{
									id: currentCard.id,
									parent_id: activeParentId,
									title: currentState.title.trim(),
									column_id: activeParentId
										? currentState.columnId
										: currentState.columnId ||
											getDefaultActiveColumnId(currentColumns),
									tags: currentState.tags || [],
									custom_fields: currentState.customFieldsState,
									content: currentState.content.trimEnd(),
								},
								{ silent: true },
							);
							if (gen !== saveGenerationRef.current) return;
							if (!needsResaveRef.current && !autoSaveTimerRef.current) {
								updateSaveStatus("saved");
							}
						} catch (err) {
							console.error("Auto-save error:", err);
							if (
								gen === saveGenerationRef.current &&
								!needsResaveRef.current
							) {
								updateSaveStatus("error");
							}
						}
					} while (needsResaveRef.current && gen === saveGenerationRef.current);
				} finally {
					settled = true;
					if (gen === saveGenerationRef.current) {
						activeSavePromiseRef.current = null;
						setIsSaving(false);
					}
				}
			})();

			if (!settled) {
				activeSavePromiseRef.current = loop;
			}
			return loop;
		},
		[updateSaveStatus],
	);

	const triggerAutoSave = useCallback(
		(newState: FormState, immediate: boolean = false) => {
			if (!latestPropsRef.current.card) return;

			updateSaveStatus("unsaved");
			if (autoSaveTimerRef.current) {
				clearTimeout(autoSaveTimerRef.current);
				autoSaveTimerRef.current = null;
			}

			if (immediate) {
				void executeSave(newState);
			} else {
				autoSaveTimerRef.current = setTimeout(() => {
					autoSaveTimerRef.current = null;
					void executeSave();
				}, 500);
			}
		},
		[executeSave, updateSaveStatus],
	);

	const flushPendingSave = useCallback(async () => {
		const hadTimer = autoSaveTimerRef.current !== null;
		if (autoSaveTimerRef.current) {
			clearTimeout(autoSaveTimerRef.current);
			autoSaveTimerRef.current = null;
		}
		if (
			latestPropsRef.current.card &&
			(hadTimer ||
				saveStatusRef.current === "unsaved" ||
				saveStatusRef.current === "error")
		) {
			await executeSave();
		}
		if (activeSavePromiseRef.current) {
			await activeSavePromiseRef.current;
		}
	}, [executeSave]);

	const handleCloseWithSave = useCallback(async () => {
		await flushPendingSave();
		onClose();
	}, [flushPendingSave, onClose]);

	const handleNavigateCard = useCallback(
		async (targetCard: Card) => {
			await flushPendingSave();
			onOpenCard?.(targetCard);
		},
		[flushPendingSave, onOpenCard],
	);

	const currentCardId = card?.id;

	// Reset local form state when modal opens or switches to a different card
	useEffect(() => {
		if (!isOpen) {
			loadedKeyRef.current = null;
			resetSaveSession();
			return;
		}

		const nextKey = currentCardId ?? "__create__";
		if (loadedKeyRef.current === nextKey) {
			return;
		}
		loadedKeyRef.current = nextKey;
		resetSaveSession();

		const {
			card: currentCard,
			initialColumnId: initColId,
			columns: currentColumns,
			customFields: currentPresetFields,
			defaultFieldName,
		} = latestPropsRef.current;

		setIsMenuOpen(false);
		setIsAddFieldOpen(false);
		setSubcardActionTarget(null);
		setIsUnlinkParentModalOpen(false);
		contentDirtyRef.current = false;

		const initialTitle = currentCard ? currentCard.title : "";
		const initialCol = currentCard
			? currentCard.column_id || ""
			: initColId || getDefaultActiveColumnId(currentColumns);
		const initialTags = currentCard?.tags ? [...currentCard.tags] : [];
		const initialContent = currentCard ? currentCard.content || "" : "";
		const initialFields = parseInitialCustomFields(
			currentCard,
			currentPresetFields,
			defaultFieldName,
		);

		setTitle(initialTitle);
		setColumnId(initialCol);
		setTags(initialTags);
		setContent(initialContent);
		setCustomFieldsState(initialFields);
		updateSaveStatus("saved");
		setParentId(currentCard?.parent_id);
		setSubcards(currentCard?.subcard_details || []);
		setParentCard(null);

		const initial: FormState = {
			title: initialTitle,
			columnId: initialCol,
			tags: initialTags,
			content: initialContent,
			customFieldsState: initialFields,
		};
		latestStateRef.current = initial;
		historyRef.current = [initial];
		historyIndexRef.current = 0;
		setCanUndo(false);
		setCanRedo(false);
	}, [isOpen, currentCardId, resetSaveSession, updateSaveStatus]);

	// Fetch full card content + parent/subcards (StrictMode-safe with cancellation)
	useEffect(() => {
		if (!isOpen || !currentCardId) {
			return;
		}

		let cancelled = false;
		const initialParentId = latestPropsRef.current.card?.parent_id;

		(async () => {
			setIsLoadingContent(true);
			try {
				const [fullCard, fetchedParent] = await Promise.all([
					fetchCardById(currentCardId),
					initialParentId
						? fetchCardById(initialParentId).catch(() => null)
						: Promise.resolve(null),
				]);

				if (cancelled) return;

				if (fullCard) {
					setSubcards(fullCard.subcard_details || []);
					if (fullCard.parent_id && fullCard.parent_id !== initialParentId) {
						setParentId(fullCard.parent_id);
						fetchCardById(fullCard.parent_id)
							.then((p) => {
								if (!cancelled) setParentCard(p);
							})
							.catch(() => {});
					} else if (fetchedParent) {
						setParentCard(fetchedParent);
					}

					if (fullCard.content !== undefined && !contentDirtyRef.current) {
						const fetchedContent = fullCard.content || "";
						setContent(fetchedContent);
						if (historyRef.current.length > 0) {
							historyRef.current[0].content = fetchedContent;
						}
						latestStateRef.current = {
							...latestStateRef.current,
							content: fetchedContent,
						};
					}
				}
			} catch (err) {
				if (!cancelled) {
					console.error("Error fetching full card detail:", err);
				}
			} finally {
				if (!cancelled) {
					setIsLoadingContent(false);
				}
			}
		})();

		return () => {
			cancelled = true;
		};
	}, [isOpen, currentCardId]);

	useEffect(() => {
		return () => {
			saveGenerationRef.current++;
			needsResaveRef.current = false;
			activeSavePromiseRef.current = null;
			if (autoSaveTimerRef.current) {
				clearTimeout(autoSaveTimerRef.current);
			}
			if (copyIdTimerRef.current) {
				clearTimeout(copyIdTimerRef.current);
			}
		};
	}, []);

	const recordHistory = useCallback(
		(newState: FormState, options?: ChangeOptions) => {
			const now = Date.now();
			const isImmediate = options?.immediate ?? false;
			const history = historyRef.current;
			const index = historyIndexRef.current;

			const newHistory = index >= 0 ? history.slice(0, index + 1) : [];

			if (
				!isImmediate &&
				newHistory.length > 0 &&
				now - lastPushTimeRef.current < 400
			) {
				newHistory[newHistory.length - 1] = newState;
			} else {
				newHistory.push(newState);
				lastPushTimeRef.current = now;
			}

			historyRef.current = newHistory;
			historyIndexRef.current = newHistory.length - 1;
			setCanUndo(newHistory.length - 1 > 0);
			setCanRedo(false);
		},
		[],
	);

	const applyFormState = useCallback(
		(targetState: FormState) => {
			setTitle(targetState.title);
			setColumnId(targetState.columnId);
			setTags(targetState.tags);
			setContent(targetState.content);
			setCustomFieldsState(targetState.customFieldsState);
			latestStateRef.current = targetState;
			triggerAutoSave(targetState, true);
		},
		[triggerAutoSave],
	);

	const handleUndo = useCallback(() => {
		const history = historyRef.current;
		const index = historyIndexRef.current;
		if (index > 0) {
			const prevIndex = index - 1;
			historyIndexRef.current = prevIndex;
			setCanUndo(prevIndex > 0);
			setCanRedo(prevIndex < history.length - 1);
			applyFormState(history[prevIndex]);
		}
	}, [applyFormState]);

	const handleRedo = useCallback(() => {
		const history = historyRef.current;
		const index = historyIndexRef.current;
		if (index < history.length - 1) {
			const nextIndex = index + 1;
			historyIndexRef.current = nextIndex;
			setCanUndo(nextIndex > 0);
			setCanRedo(nextIndex < history.length - 1);
			applyFormState(history[nextIndex]);
		}
	}, [applyFormState]);

	useEffect(() => {
		if (!isOpen) return;

		const handleKeyDown = (e: KeyboardEvent) => {
			if (document.querySelector("dialog:modal")) return;
			if (e.key === "Escape") {
				if (isDraggingCustomFieldRef.current) return;
				e.preventDefault();
				if (isUnlinkParentModalOpen) {
					setIsUnlinkParentModalOpen(false);
					return;
				}
				if (subcardActionTarget) {
					setSubcardActionTarget(null);
					return;
				}
				if (isAddFieldOpen) {
					setIsAddFieldOpen(false);
					return;
				}
				if (isMenuOpen) {
					setIsMenuOpen(false);
					return;
				}
				void handleCloseWithSave();
				return;
			}

			const isMod = e.metaKey || e.ctrlKey;
			const key = e.key.toLowerCase();
			if (isMod && !e.isComposing && (key === "z" || key === "y")) {
				// Let native Undo/Redo work inside text inputs (MarkdownEditor handles its own Undo/Redo)
				const target = e.target;
				const isNativeEditable =
					(target instanceof HTMLInputElement &&
						!NON_TEXT_INPUT_TYPES.has(target.type)) ||
					target instanceof HTMLTextAreaElement ||
					(target instanceof HTMLElement && target.isContentEditable);
				if (isNativeEditable) {
					return;
				}
				e.preventDefault();
				e.stopPropagation();
				if (key === "z" && !e.shiftKey) {
					handleUndo();
				} else {
					handleRedo();
				}
			}
		};

		window.addEventListener("keydown", handleKeyDown);
		return () => {
			window.removeEventListener("keydown", handleKeyDown);
		};
	}, [
		isOpen,
		isUnlinkParentModalOpen,
		subcardActionTarget,
		isAddFieldOpen,
		isMenuOpen,
		handleCloseWithSave,
		handleUndo,
		handleRedo,
	]);

	if (!isOpen) return null;

	const commitChange = (patch: Partial<FormState>, options?: ChangeOptions) => {
		const newState: FormState = {
			...latestStateRef.current,
			...patch,
		};
		latestStateRef.current = newState;
		recordHistory(newState, options);
		triggerAutoSave(newState, options?.immediate ?? false);
	};

	const handleTitleChange = (newTitle: string) => {
		setTitle(newTitle);
		commitChange({ title: newTitle }, { immediate: false });
	};

	const handleColumnIdChange = (newColumnId: string) => {
		setColumnId(newColumnId);
		commitChange({ columnId: newColumnId }, { immediate: true });
	};

	const handleTagsChange = (newTags: string[]) => {
		setTags(newTags);
		commitChange({ tags: newTags }, { immediate: true });
	};

	const handleCustomFieldsChange = (
		nextFields: CustomFieldValue[],
		immediate: boolean,
	) => {
		setCustomFieldsState(nextFields);
		commitChange({ customFieldsState: nextFields }, { immediate });
	};

	const handleContentChange = (newContent: string, options?: ChangeOptions) => {
		contentDirtyRef.current = true;
		setContent(newContent);
		commitChange(
			{
				content: newContent,
				selectionStart: options?.selectionStart,
				selectionEnd: options?.selectionEnd,
			},
			options,
		);
	};

	const handleCopyCardId = async () => {
		if (!card) return;
		const ok = await copyTextToClipboard(card.id);
		if (!ok) return;
		setIsIdCopied(true);
		if (copyIdTimerRef.current) {
			clearTimeout(copyIdTimerRef.current);
		}
		copyIdTimerRef.current = setTimeout(() => setIsIdCopied(false), 1500);
	};

	const handleSubmit = async (e: React.FormEvent) => {
		e.preventDefault();

		if (card) {
			await executeSave();
			return;
		}

		if (!title.trim()) return;

		setIsSaving(true);
		try {
			await onSave({
				title: title.trim(),
				column_id: columnId || getDefaultActiveColumnId(columns),
				tags: tags || [],
				custom_fields: customFieldsState,
				content: content.trimEnd(),
			});
			onClose();
		} finally {
			setIsSaving(false);
		}
	};

	const handleDuplicate = async () => {
		if (!card || !onDuplicate || isDuplicating) return;
		setIsDuplicating(true);
		try {
			await flushPendingSave();
			const latestTitle = latestStateRef.current.title.trim() || card.title;
			const latestColumnId = latestStateRef.current.columnId;
			onDuplicate({
				...card,
				title: latestTitle,
				column_id: latestColumnId,
				parent_id: currentParentId,
			});
		} finally {
			setIsDuplicating(false);
		}
	};

	const handleDelete = async () => {
		if (!card || !onDelete) return;
		if (confirm(t("cardModal.deleteConfirm"))) {
			setIsSaving(true);
			try {
				await onDelete(card.id);
				onClose();
			} finally {
				setIsSaving(false);
			}
		}
	};

	const actionMenuGroups: ActionMenuGroup[] = [];
	if (card && onDuplicate) {
		actionMenuGroups.push({
			id: "actions",
			items: [
				{
					id: "duplicate",
					label: isDuplicating
						? t("cardModal.duplicating")
						: t("cardModal.duplicate"),
					icon: <CopyPlus className="w-4 h-4" />,
					disabled: isSaving || isDuplicating,
					onSelect: handleDuplicate,
				},
			],
		});
	}
	if (card && onDelete) {
		actionMenuGroups.push({
			id: "danger",
			items: [
				{
					id: "delete",
					label: t("cardModal.delete"),
					icon: <Trash2 className="w-4 h-4" />,
					disabled: isSaving || isDuplicating,
					variant: "danger",
					onSelect: handleDelete,
				},
			],
		});
	}

	const handleRefreshBoard = async () => {
		await onRefresh?.();
	};

	return (
		<div className="fixed inset-0 z-50 flex items-center justify-center p-1 sm:p-2 bg-black/60 backdrop-blur-sm animate-in fade-in duration-200">
			<div
				className={`w-full bg-[var(--modal-bg)] text-[var(--text-primary)] rounded-2xl border border-[var(--border-color)] shadow-2xl overflow-hidden transition-all duration-300 ${
					isMaximized
						? "w-[99vw] h-[98vh] max-w-none max-h-none"
						: "w-[98vw] max-w-7xl h-[97vh]"
				}`}
			>
				<form
					onSubmit={handleSubmit}
					className="h-full flex flex-col overflow-hidden"
				>
					{/* Header */}
					<div className="flex items-center justify-between gap-2 px-4 sm:px-6 py-4 border-b border-[var(--border-color)]">
						<div className="flex items-center gap-2 sm:gap-2.5 min-w-0">
							<FileText className="w-5 h-5 text-blue-500 shrink-0" />
							<h2 className="text-lg font-bold text-[var(--text-primary)] whitespace-nowrap shrink-0">
								{card ? t("cardModal.editTitle") : t("cardModal.createTitle")}
							</h2>
							{card && (
								<button
									type="button"
									onClick={handleCopyCardId}
									className="flex items-center space-x-1 min-w-0 max-w-[120px] sm:max-w-[180px] md:max-w-none text-xs font-mono text-[var(--text-muted)] hover:text-blue-400 bg-[var(--bg-input)] hover:bg-[var(--bg-card)] px-2 py-0.5 rounded-lg border border-[var(--border-color)] transition-all cursor-pointer group/id"
									title={t("cardModal.copyId")}
								>
									{isIdCopied ? (
										<>
											<Check className="w-3 h-3 text-emerald-400 shrink-0" />
											<span className="text-emerald-400 font-sans font-medium text-[11px] truncate">
												{t("cardModal.copied")}
											</span>
										</>
									) : (
										<>
											<Copy className="w-3 h-3 shrink-0 group-hover/id:scale-110 transition-transform" />
											<span className="text-[11px] truncate">{card.id}</span>
										</>
									)}
								</button>
							)}
						</div>
						<div className="flex items-center space-x-2 shrink-0">
							{card ? (
								<button
									type="button"
									onClick={() => executeSave()}
									className={`flex items-center space-x-1.5 px-3 py-1.5 text-xs font-semibold rounded-xl border transition-all cursor-pointer ${
										saveStatus === "saved"
											? "bg-emerald-500/10 text-emerald-400 border-emerald-500/30"
											: saveStatus === "saving"
												? "bg-blue-500/10 text-blue-400 border-blue-500/30"
												: saveStatus === "error"
													? "bg-rose-500/10 text-rose-400 border-rose-500/30 hover:bg-rose-500/20"
													: "bg-amber-500/10 text-amber-400 border-amber-500/30 hover:bg-amber-500/20"
									}`}
									title={
										saveStatus === "error" && !title.trim()
											? t("cardModal.titleRequired")
											: t("cardModal.manualSaveTooltip")
									}
								>
									{saveStatus === "saved" && (
										<>
											<Check className="w-3.5 h-3.5 text-emerald-400" />
											<span>{t("cardModal.saved")}</span>
										</>
									)}
									{saveStatus === "saving" && (
										<>
											<Loader2 className="w-3.5 h-3.5 text-blue-400 animate-spin" />
											<span>{t("cardModal.saving")}</span>
										</>
									)}
									{saveStatus === "unsaved" && (
										<>
											<Clock className="w-3.5 h-3.5 text-amber-400" />
											<span>{t("cardModal.unsaved")}</span>
										</>
									)}
									{saveStatus === "error" && (
										<>
											<AlertCircle className="w-3.5 h-3.5 text-rose-400" />
											<span>
												{!title.trim()
													? t("cardModal.titleRequired")
													: t("cardModal.saveError")}
											</span>
										</>
									)}
								</button>
							) : (
								<button
									type="submit"
									disabled={isSaving}
									className="flex items-center space-x-1.5 px-4 py-1.5 text-sm font-semibold text-white bg-blue-600 hover:bg-blue-500 rounded-xl shadow-md shadow-blue-600/30 transition-all disabled:opacity-50"
								>
									<Save className="w-4 h-4" />
									<span>
										{isSaving ? t("cardModal.saving") : t("cardModal.save")}
									</span>
								</button>
							)}

							{card && actionMenuGroups.length > 0 && (
								<ActionMenu
									triggerLabel={t("cardModal.actionsMenu")}
									triggerIcon={<MoreVertical className="w-5 h-5" />}
									groups={actionMenuGroups}
									onOpenChange={setIsMenuOpen}
								/>
							)}

							<button
								type="button"
								onClick={() => setIsMaximized(!isMaximized)}
								className="text-[var(--text-secondary)] hover:opacity-80 p-1.5 rounded-lg transition-colors"
								title={isMaximized ? t("modal.minimize") : t("modal.maximize")}
							>
								{isMaximized ? (
									<Minimize2 className="w-5 h-5" />
								) : (
									<Maximize2 className="w-5 h-5" />
								)}
							</button>
							<button
								type="button"
								onClick={handleCloseWithSave}
								className="text-[var(--text-secondary)] hover:opacity-80 p-1.5 rounded-lg transition-colors"
							>
								<X className="w-5 h-5" />
							</button>
						</div>
					</div>

					{/* Form Body */}
					<div className="p-4 sm:p-6 pb-8 sm:pb-12 space-y-4 overflow-y-auto flex-1 flex flex-col">
						{/* Title */}
						<div>
							<label className="block text-xs font-semibold text-[var(--text-secondary)] uppercase tracking-wider mb-1.5">
								{t("cardModal.titleLabel")}{" "}
								<span className="text-rose-500">*</span>
							</label>
							<input
								type="text"
								required
								value={title}
								onChange={(e) => handleTitleChange(e.target.value)}
								placeholder={t("cardModal.titlePlaceholder")}
								className="w-full px-3.5 py-2 text-sm bg-[var(--bg-input)] border border-[var(--border-color)] rounded-xl text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-blue-500 focus:ring-1 focus:ring-blue-500"
							/>
						</div>

						{/* Column Selector */}
						{selectableColumns.length > 0 && (
							<div>
								<label className="block text-xs font-semibold text-[var(--text-secondary)] uppercase tracking-wider mb-1.5 flex items-center gap-1">
									<Columns className="w-3.5 h-3.5 text-[var(--text-muted)]" />{" "}
									{t("createModal.columnLabel")}
								</label>
								<div className="relative flex items-center">
									<select
										value={columnId}
										onChange={(e) => handleColumnIdChange(e.target.value)}
										className="w-full py-2 px-3.5 pr-9 text-sm bg-[var(--bg-input)] border border-[var(--border-color)] rounded-xl text-[var(--text-primary)] focus:outline-none focus:border-blue-500 appearance-none cursor-pointer font-medium"
									>
										{(Boolean(currentParentId) || !columnId) && (
											<option
												value=""
												className="bg-[var(--modal-bg)] text-[var(--text-muted)]"
											>
												-
											</option>
										)}
										{selectableColumns.map((col) => {
											const suffix = isColumnArchived(col)
												? ` (${t("column.archivedBadge")})`
												: col.visible === false
													? ` (${t("column.hiddenBadge")})`
													: "";
											return (
												<option
													key={col.id}
													value={col.id}
													className="bg-[var(--modal-bg)] text-[var(--text-primary)]"
												>
													{col.name}
													{suffix}
												</option>
											);
										})}
									</select>
									<ChevronDown className="absolute right-3 w-4 h-4 text-[var(--text-secondary)] pointer-events-none" />
								</div>
							</div>
						)}

						{/* Custom Fields Section */}
						<CustomFieldsSection
							fields={customFieldsState}
							presetFields={customFields}
							modalInstanceId={modalInstanceId}
							isAddFieldOpen={isAddFieldOpen}
							onSetAddFieldOpen={setIsAddFieldOpen}
							onChangeFields={handleCustomFieldsChange}
							onDragStateChange={(isDragging) => {
								isDraggingCustomFieldRef.current = isDragging;
							}}
						/>

						{/* Unified Hierarchy (Subcards & Parent) Section */}
						{card && (
							<CardHierarchySection
								card={card}
								columns={activeColumns}
								currentColumnId={columnId}
								currentParentId={currentParentId}
								parentCard={parentCard}
								subcards={subcards}
								subcardActionTarget={subcardActionTarget}
								onSetSubcardActionTarget={setSubcardActionTarget}
								isUnlinkParentModalOpen={isUnlinkParentModalOpen}
								onSetIsUnlinkParentModalOpen={setIsUnlinkParentModalOpen}
								onParentChange={(newParentId, newParentCard, newColumnId) => {
									setParentId(newParentId);
									setParentCard(newParentCard);
									latestPropsRef.current.currentParentId = newParentId;
									if (newColumnId !== undefined) {
										setColumnId(newColumnId);
										latestStateRef.current = {
											...latestStateRef.current,
											columnId: newColumnId,
										};
										if (historyRef.current[historyIndexRef.current]) {
											historyRef.current[historyIndexRef.current] = {
												...historyRef.current[historyIndexRef.current],
												columnId: newColumnId,
											};
										}
									}
								}}
								onSubcardsChange={setSubcards}
								onReloadHierarchy={reloadHierarchy}
								onSaveSubcards={async (cardId, subcardRefs) => {
									await onSave(
										{ id: cardId, subcards: subcardRefs },
										{ silent: true },
									);
								}}
								onRefreshBoard={handleRefreshBoard}
								onOpenCard={handleNavigateCard}
							/>
						)}

						{/* Tags */}
						<div>
							<label className="block text-xs font-semibold text-[var(--text-secondary)] uppercase tracking-wider mb-1.5 flex items-center gap-1">
								<Tag className="w-3.5 h-3.5 text-[var(--text-muted)]" />{" "}
								{t("cardModal.tagsLabel")}
							</label>
							<TagInput
								tags={tags}
								onChange={handleTagsChange}
								availableTags={availableTags}
								placeholder={t("cardModal.tagsPlaceholder")}
							/>
						</div>

						{/* Content (Markdown Body) */}
						<div className="flex-1 flex flex-col min-h-[600px] relative">
							<label className="block text-xs font-semibold text-[var(--text-secondary)] uppercase tracking-wider mb-1.5 flex items-center justify-between">
								<span className="flex items-center gap-1">
									<AlignLeft className="w-3.5 h-3.5 text-[var(--text-muted)]" />{" "}
									{t("cardModal.contentLabel")}
								</span>
								{isLoadingContent && (
									<span className="flex items-center gap-1 text-xs text-blue-500 font-normal normal-case">
										<Loader2 className="w-3 h-3 animate-spin" />
										<span>{t("common.loading")}</span>
									</span>
								)}
							</label>
							<MarkdownEditor
								value={content}
								onChange={handleContentChange}
								placeholder={t("cardModal.contentPlaceholder")}
								onUndo={handleUndo}
								onRedo={handleRedo}
								canUndo={canUndo}
								canRedo={canRedo}
							/>
						</div>
					</div>
				</form>
			</div>
		</div>
	);
};
