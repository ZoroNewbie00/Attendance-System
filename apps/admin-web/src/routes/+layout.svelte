<script lang="ts">
	import '../app.css';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import adminApi from '$lib/api/client';
	let { children } = $props();

	let currentPath = $derived($page.url.pathname);

	const navItems = [
		{ path: '/', icon: '📊', label: 'Dashboard' },
		{ path: '/users', icon: '👥', label: 'Users' },
		{ path: '/courses', icon: '📚', label: 'Courses' },
		{ path: '/enrollments', icon: '📋', label: 'Enrollments' },
		{ path: '/sessions', icon: '📍', label: 'Sessions' },
		{ path: '/leave', icon: '🗓️', label: 'Leave Requests' },
		{ path: '/risk', icon: '🚨', label: 'Dropout Risk' },
		{ path: '/reports', icon: '📥', label: 'Reports & Export' },
		{ path: '/audit', icon: '🔍', label: 'Audit Log' },
		{ path: '/settings', icon: '⚙️', label: 'Settings' },
	];

	async function handleLogout() {
		await adminApi.logout();
		goto('/login');
	}
</script>

<div class="min-h-screen flex">
	<!-- Sidebar -->
	<aside class="w-64 bg-slate-900 border-r border-slate-800 flex flex-col flex-shrink-0">
		<!-- Logo -->
		<div class="p-4 border-b border-slate-800">
			<div class="flex items-center gap-3">
				<div class="w-9 h-9 rounded-xl bg-indigo-600 flex items-center justify-center shadow-lg shadow-indigo-900/40">
					<span class="text-white font-bold text-sm">A</span>
				</div>
				<div>
					<h1 class="text-sm font-bold text-white">AttendSync</h1>
					<p class="text-[10px] text-slate-500 uppercase tracking-wider">Admin Console</p>
				</div>
			</div>
		</div>

		<!-- Navigation -->
		<nav class="flex-1 p-3 space-y-0.5 overflow-y-auto">
			{#each navItems as item}
				<a
					href={item.path}
					class="sidebar-link"
					class:sidebar-link-active={currentPath === item.path}
				>
					<span class="text-base">{item.icon}</span>
					<span>{item.label}</span>
				</a>
			{/each}
		</nav>

		<!-- Footer -->
		<div class="p-3 border-t border-slate-800">
			<div class="flex items-center gap-3 px-3 py-2">
				<div class="w-8 h-8 rounded-full bg-indigo-800 flex items-center justify-center">
					<span class="text-xs font-semibold text-indigo-200">AD</span>
				</div>
				<div class="flex-1 min-w-0">
					<p class="text-sm font-medium text-white truncate">Admin</p>
					<p class="text-[10px] text-slate-500">admin@college.edu</p>
				</div>
				<button onclick={handleLogout} class="text-xs text-slate-500 hover:text-white transition-colors" title="Logout">
					🚪
				</button>
			</div>
		</div>
	</aside>

	<!-- Main content -->
	<main class="flex-1 overflow-y-auto">
		{@render children()}
	</main>
</div>
