<!-- CountdownRing.svelte — Animated circular countdown timer -->
<script lang="ts">
	import { onMount, onDestroy } from 'svelte';

	interface Props {
		totalSeconds: number;
		remainingSeconds: number;
		size?: number;
		strokeWidth?: number;
		status?: 'waiting' | 'active' | 'success' | 'error';
	}

	let { totalSeconds, remainingSeconds, size = 160, strokeWidth = 6, status = 'active' }: Props = $props();

	const radius = (size - strokeWidth) / 2;
	const circumference = 2 * Math.PI * radius;
	const center = size / 2;

	let progress = $derived(remainingSeconds / totalSeconds);
	let dashOffset = $derived(circumference * (1 - progress));

	let minutes = $derived(Math.floor(remainingSeconds / 60));
	let seconds = $derived(remainingSeconds % 60);
	let timeDisplay = $derived(
		`${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
	);

	let isUrgent = $derived(remainingSeconds <= 30);
	let isCritical = $derived(remainingSeconds <= 10);

	let strokeColor = $derived(
		status === 'success' ? '#059669' :
		status === 'error' ? '#E11D48' :
		isCritical ? '#E11D48' :
		isUrgent ? '#D97706' :
		'#4F46E5'
	);

	let bgColor = $derived(
		status === 'success' ? '#ECFDF5' :
		status === 'error' ? '#FFF1F2' :
		isCritical ? '#FFF1F2' :
		isUrgent ? '#FFFBEB' :
		'#EEF2FF'
	);

	let labelText = $derived(
		status === 'success' ? 'Marked!' :
		status === 'error' ? 'Failed' :
		remainingSeconds <= 0 ? 'Expired' :
		'remaining'
	);
</script>

<div class="relative inline-flex items-center justify-center" style="width: {size}px; height: {size}px;">
	<!-- Background circle -->
	<div class="absolute inset-0 rounded-full transition-colors duration-500" style="background-color: {bgColor};" />

	<!-- SVG Ring -->
	<svg
		width={size}
		height={size}
		class="absolute inset-0 -rotate-90 transition-all duration-1000"
		viewBox="0 0 {size} {size}"
	>
		<!-- Track -->
		<circle
			cx={center}
			cy={center}
			r={radius}
			stroke="#E2E8F0"
			stroke-width={strokeWidth}
			fill="none"
		/>
		<!-- Progress -->
		<circle
			cx={center}
			cy={center}
			r={radius}
			stroke={strokeColor}
			stroke-width={strokeWidth}
			fill="none"
			stroke-linecap="round"
			stroke-dasharray={circumference}
			stroke-dashoffset={dashOffset}
			class="transition-all duration-1000 ease-linear"
		/>
	</svg>

	<!-- Center content -->
	<div class="relative z-10 flex flex-col items-center justify-center">
		{#if status === 'success'}
			<svg class="w-12 h-12 text-success-600 animate-check-bounce" fill="none" stroke="currentColor" viewBox="0 0 24 24">
				<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M5 13l4 4L19 7" />
			</svg>
		{:else if status === 'error'}
			<svg class="w-12 h-12 text-danger-600" fill="none" stroke="currentColor" viewBox="0 0 24 24">
				<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M6 18L18 6M6 6l12 12" />
			</svg>
		{:else}
			<span
				class="font-mono font-bold tabular-nums transition-colors duration-500"
				class:text-3xl={size >= 140}
				class:text-2xl={size < 140}
				style="color: {strokeColor};"
				class:animate-pulse={isCritical}
			>
				{timeDisplay}
			</span>
		{/if}
		<span class="text-xs font-medium text-text-muted mt-0.5">{labelText}</span>
	</div>

	<!-- Pulse ring when urgent -->
	{#if isUrgent && status === 'active'}
		<div
			class="absolute inset-0 rounded-full animate-ping opacity-20"
			style="border: 2px solid {strokeColor};"
		/>
	{/if}
</div>
