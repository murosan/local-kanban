import { ChevronDown, Columns, CopyPlus, X } from "lucide-react";
import type React from "react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useI18n } from "../i18n/useI18n";
import type { Card, Column } from "../types/card";
import {
	getActiveColumns,
	getDefaultActiveColumnId,
	isColumnArchived,
} from "../utils/columnSettings";
import { buildDuplicateTitle } from "../utils/duplicateTitle";

interface DuplicateCardModalProps {
	isOpen: boolean;
	card: Card | null;
	columns: Column[];
	onClose: () => void;
	onDuplicate: (
		card: Card,
		payload: { title: string; column_id: string },
	) => Promise<boolean>;
}

export function resolveDuplicateSelectableColumns(
	columns: Column[],
	currentColumnId?: string,
): Column[] {
	const activeColumns = getActiveColumns(columns).sort(
		(a, b) => (a.order ?? 0) - (b.order ?? 0),
	);
	if (!currentColumnId) return activeColumns;
	const currentCol = columns.find((col) => col.id === currentColumnId);
	if (currentCol && isColumnArchived(currentCol)) {
		return [...activeColumns, currentCol];
	}
	return activeColumns;
}

export function resolveInitialDuplicateColumnId(
	card: Pick<Card, "column_id" | "parent_id">,
	columns: Column[],
): string {
	const isSubcard = Boolean(card.parent_id);
	const selectableColumns = resolveDuplicateSelectableColumns(
		columns,
		card.column_id,
	);
	if (isSubcard) {
		return card.column_id &&
			selectableColumns.some((col) => col.id === card.column_id)
			? card.column_id
			: "";
	}
	if (
		card.column_id &&
		selectableColumns.some((col) => col.id === card.column_id)
	) {
		return card.column_id;
	}
	return getDefaultActiveColumnId(columns);
}

export const DuplicateCardModal: React.FC<DuplicateCardModalProps> = ({
	isOpen,
	card,
	columns = [],
	onClose,
	onDuplicate,
}) => {
	const { t } = useI18n();
	const headingId = useId();
	const titleInputId = useId();
	const columnSelectId = useId();

	const dialogRef = useRef<HTMLDialogElement>(null);
	const inputRef = useRef<HTMLInputElement>(null);
	const isSubmittingRef = useRef(false);
	const onCloseRef = useRef(onClose);
	onCloseRef.current = onClose;

	const isSubcard = Boolean(card?.parent_id);

	const selectableColumns = useMemo(
		() => resolveDuplicateSelectableColumns(columns, card?.column_id),
		[columns, card?.column_id],
	);

	const [title, setTitle] = useState(() =>
		card ? buildDuplicateTitle(card.title, t("cardModal.duplicateSuffix")) : "",
	);
	const [columnId, setColumnId] = useState(() =>
		card ? resolveInitialDuplicateColumnId(card, columns) : "",
	);
	const [isSubmitting, setIsSubmitting] = useState(false);

	useEffect(() => {
		if (!isOpen || !card) return;
		setTitle(buildDuplicateTitle(card.title, t("cardModal.duplicateSuffix")));
		setColumnId(resolveInitialDuplicateColumnId(card, columns));
		setIsSubmitting(false);
		isSubmittingRef.current = false;
	}, [isOpen, card, columns, t]);

	useEffect(() => {
		const dialog = dialogRef.current;
		if (!isOpen || !card || !dialog) return;

		if (!dialog.open) {
			dialog.showModal();
		}

		// Select the pre-filled title so the user can type immediately or press Enter
		inputRef.current?.focus();
		inputRef.current?.select();

		const handleCancel = (e: Event) => {
			if (isSubmittingRef.current) {
				e.preventDefault();
			}
		};

		const handleClose = () => {
			// Ignore stale async `close` events queued by React StrictMode effect cleanup
			// before the second effect invocation immediately re-opens the dialog.
			if (dialog.open) return;
			dialog.returnValue = "";
			onCloseRef.current();
		};

		dialog.addEventListener("cancel", handleCancel);
		dialog.addEventListener("close", handleClose);

		// Fallback for browsers without native closedby="any" support (e.g. Safari)
		let cleanupLightDismiss: (() => void) | undefined;
		if (!("closedBy" in HTMLDialogElement.prototype)) {
			const isOutside = (e: PointerEvent) => {
				const rect = dialog.getBoundingClientRect();
				return (
					e.clientX < rect.left ||
					e.clientX > rect.right ||
					e.clientY < rect.top ||
					e.clientY > rect.bottom
				);
			};
			let pressedOutside = false;
			const handlePointerDown = (e: PointerEvent) => {
				pressedOutside = isOutside(e);
			};
			const handlePointerUp = (e: PointerEvent) => {
				if (pressedOutside && isOutside(e) && !isSubmittingRef.current) {
					dialog.close();
				}
				pressedOutside = false;
			};
			dialog.addEventListener("pointerdown", handlePointerDown);
			dialog.addEventListener("pointerup", handlePointerUp);
			cleanupLightDismiss = () => {
				dialog.removeEventListener("pointerdown", handlePointerDown);
				dialog.removeEventListener("pointerup", handlePointerUp);
			};
		}

		return () => {
			dialog.removeEventListener("cancel", handleCancel);
			dialog.removeEventListener("close", handleClose);
			cleanupLightDismiss?.();
			if (dialog.open) {
				dialog.close();
			}
		};
	}, [isOpen, card]);

	if (!isOpen || !card) return null;

	const handleRequestClose = () => {
		if (isSubmittingRef.current) return;
		dialogRef.current?.close();
	};

	const handleSubmit = async (e: React.FormEvent) => {
		e.preventDefault();
		const trimmedTitle = title.trim();
		if (!trimmedTitle || isSubmitting) return;

		setIsSubmitting(true);
		isSubmittingRef.current = true;
		try {
			const resolvedColumnId = isSubcard
				? columnId
				: columnId || getDefaultActiveColumnId(columns);
			const ok = await onDuplicate(card, {
				title: trimmedTitle,
				column_id: resolvedColumnId,
			});
			if (ok) {
				isSubmittingRef.current = false;
				dialogRef.current?.close();
			}
		} finally {
			setIsSubmitting(false);
			isSubmittingRef.current = false;
		}
	};

	return (
		<dialog
			ref={dialogRef}
			aria-labelledby={headingId}
			{...({ closedby: "any" } as Record<string, string>)}
			className="m-auto w-[calc(100%-2rem)] max-w-md p-0 bg-[var(--modal-bg)] border border-[var(--border-color)] rounded-2xl shadow-2xl overflow-hidden text-[var(--text-primary)] open:flex open:flex-col"
		>
			{/* Modal Header */}
			<div className="flex items-center justify-between px-5 py-4 border-b border-[var(--border-color)]">
				<div className="flex items-center space-x-2">
					<div className="p-1.5 rounded-lg bg-blue-500/10 text-blue-500">
						<CopyPlus className="w-5 h-5" aria-hidden="true" />
					</div>
					<h2 id={headingId} className="text-base font-bold tracking-tight">
						{t("duplicateModal.title")}
					</h2>
				</div>
				<button
					type="button"
					onClick={handleRequestClose}
					disabled={isSubmitting}
					className="p-1.5 rounded-lg text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-card)] transition-colors disabled:opacity-50"
					aria-label={t("common.close")}
				>
					<X className="w-5 h-5" aria-hidden="true" />
				</button>
			</div>

			{/* Modal Form */}
			<form onSubmit={handleSubmit} className="p-5 space-y-4">
				{/* Title Input */}
				<div className="space-y-1.5">
					<label
						htmlFor={titleInputId}
						className="block text-xs font-semibold text-[var(--text-secondary)] uppercase tracking-wider"
					>
						{t("cardModal.titleLabel")}
					</label>
					<input
						id={titleInputId}
						ref={inputRef}
						type="text"
						required
						autoFocus
						value={title}
						onChange={(e) => setTitle(e.target.value)}
						placeholder={t("duplicateModal.titlePlaceholder")}
						className="w-full px-3.5 py-2 text-sm bg-[var(--bg-input)] border border-[var(--border-color)] rounded-xl text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-blue-500 focus:ring-2 focus:ring-blue-500/20 transition-all font-medium"
					/>
				</div>

				{/* Column Select */}
				{selectableColumns.length > 0 && (
					<div className="space-y-1.5">
						<label
							htmlFor={columnSelectId}
							className="block text-xs font-semibold text-[var(--text-secondary)] uppercase tracking-wider"
						>
							{t("duplicateModal.columnLabel")}
						</label>
						<div className="relative flex items-center">
							<Columns
								className="absolute left-3 w-4 h-4 text-[var(--text-muted)] pointer-events-none"
								aria-hidden="true"
							/>
							<select
								id={columnSelectId}
								value={columnId}
								onChange={(e) => setColumnId(e.target.value)}
								className="w-full pl-9 pr-9 py-2 text-sm bg-[var(--bg-input)] border border-[var(--border-color)] rounded-xl text-[var(--text-primary)] focus:outline-none focus:border-blue-500 focus:ring-2 focus:ring-blue-500/20 transition-all appearance-none cursor-pointer font-medium"
							>
								{isSubcard && (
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
							<ChevronDown
								className="absolute right-3 w-4 h-4 text-[var(--text-secondary)] pointer-events-none"
								aria-hidden="true"
							/>
						</div>
					</div>
				)}

				{/* Form Actions */}
				<div className="flex items-center justify-end space-x-2 pt-3 border-t border-[var(--border-color)]">
					<button
						type="button"
						onClick={handleRequestClose}
						disabled={isSubmitting}
						className="px-4 py-2 text-xs font-semibold text-[var(--text-secondary)] hover:text-[var(--text-primary)] bg-[var(--bg-card)] hover:bg-[var(--bg-input)] border border-[var(--border-color)] rounded-xl transition-all active:scale-95 disabled:opacity-50"
					>
						{t("cardModal.cancel")}
					</button>
					<button
						type="submit"
						disabled={!title.trim() || isSubmitting}
						className="flex items-center space-x-1.5 px-4 py-2 text-xs font-semibold text-white bg-blue-600 hover:bg-blue-500 rounded-xl transition-all shadow-md shadow-blue-500/20 disabled:opacity-50 disabled:cursor-not-allowed active:scale-95"
					>
						{isSubmitting ? (
							<span>{t("cardModal.duplicating")}</span>
						) : (
							<>
								<CopyPlus className="w-3.5 h-3.5" aria-hidden="true" />
								<span>{t("cardModal.duplicate")}</span>
							</>
						)}
					</button>
				</div>
			</form>
		</dialog>
	);
};
