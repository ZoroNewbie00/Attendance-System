<script lang="ts">
	// Admin Users CRUD page
	let searchQuery = $state('');
	let roleFilter = $state('ALL');
	let showCreateModal = $state(false);

	let users = $state([
		{ id: '1', collegeId: 'ADM001', name: 'System Admin', email: 'admin@college.edu', role: 'ADMIN', isActive: true, lastLogin: '2h ago' },
		{ id: '2', collegeId: 'PROF001', name: 'Dr. Anita Sharma', email: 'sharma@college.edu', role: 'PROFESSOR', isActive: true, lastLogin: '1h ago' },
		{ id: '3', collegeId: 'PROF002', name: 'Dr. Rajesh Patel', email: 'patel@college.edu', role: 'PROFESSOR', isActive: true, lastLogin: '4h ago' },
		{ id: '4', collegeId: 'CS2023001', name: 'Amit Joshi', email: 'amit.j@student.edu', role: 'STUDENT', isActive: true, lastLogin: '30m ago' },
		{ id: '5', collegeId: 'CS2023002', name: 'Priya Singh', email: 'priya.s@student.edu', role: 'STUDENT', isActive: true, lastLogin: '2h ago' },
		{ id: '6', collegeId: 'CS2023042', name: 'Rahul Kumar', email: 'rahul.k@student.edu', role: 'STUDENT', isActive: false, lastLogin: '1d ago' },
	]);

	let filteredUsers = $derived(
		users.filter(u => {
			const matchesSearch = !searchQuery ||
				u.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
				u.collegeId.toLowerCase().includes(searchQuery.toLowerCase()) ||
				u.email.toLowerCase().includes(searchQuery.toLowerCase());
			const matchesRole = roleFilter === 'ALL' || u.role === roleFilter;
			return matchesSearch && matchesRole;
		})
	);

	// New user form
	let newUser = $state({ collegeId: '', name: '', email: '', role: 'STUDENT', password: '' });
</script>

<svelte:head>
	<title>Users — AttendSync Admin</title>
</svelte:head>

<div class="p-6 space-y-6">
	<!-- Header -->
	<div class="flex items-center justify-between">
		<div>
			<h1 class="text-2xl font-bold text-white">Users</h1>
			<p class="text-sm text-slate-400 mt-0.5">Manage students, faculty, and administrators</p>
		</div>
		<button onclick={() => showCreateModal = true} class="btn-primary">
			<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
				<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" />
			</svg>
			Add User
		</button>
	</div>

	<!-- Filters -->
	<div class="flex items-center gap-3">
		<div class="flex-1">
			<input
				type="text"
				bind:value={searchQuery}
				placeholder="Search by name, college ID, or email..."
				class="input"
			/>
		</div>
		<select bind:value={roleFilter} class="input w-auto">
			<option value="ALL">All Roles</option>
			<option value="STUDENT">Students</option>
			<option value="PROFESSOR">Faculty</option>
			<option value="ADMIN">Admins</option>
		</select>
	</div>

	<!-- Users Table -->
	<div class="card">
		<div class="table-container">
			<table class="table">
				<thead>
					<tr>
						<th>User</th>
						<th>College ID</th>
						<th>Role</th>
						<th>Status</th>
						<th>Last Login</th>
						<th>Actions</th>
					</tr>
				</thead>
				<tbody>
					{#each filteredUsers as user}
						<tr class="animate-fade-in">
							<td>
								<div class="flex items-center gap-3">
									<div class="w-8 h-8 rounded-full bg-slate-700 flex items-center justify-center">
										<span class="text-xs font-semibold text-slate-300">
											{user.name.split(' ').map(n => n[0]).join('').slice(0, 2)}
										</span>
									</div>
									<div>
										<p class="text-sm font-medium text-white">{user.name}</p>
										<p class="text-xs text-slate-500">{user.email}</p>
									</div>
								</div>
							</td>
							<td class="font-mono text-xs text-slate-300">{user.collegeId}</td>
							<td>
								<span class:badge-info={user.role === 'STUDENT'}
								      class:badge-success={user.role === 'PROFESSOR'}
								      class:badge-warning={user.role === 'ADMIN'}
								      class="badge">
									{user.role}
								</span>
							</td>
							<td>
								{#if user.isActive}
									<span class="badge-success">Active</span>
								{:else}
									<span class="badge-danger">Suspended</span>
								{/if}
							</td>
							<td class="text-xs text-slate-400">{user.lastLogin}</td>
							<td>
								<div class="flex items-center gap-1">
									<button class="btn-ghost btn-sm">Edit</button>
									{#if user.isActive}
										<button class="btn-ghost btn-sm text-amber-400">Suspend</button>
									{:else}
										<button class="btn-ghost btn-sm text-emerald-400">Activate</button>
									{/if}
								</div>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<div class="px-4 py-3 border-t border-slate-800 text-xs text-slate-500">
			Showing {filteredUsers.length} of {users.length} users
		</div>
	</div>

	<!-- Create User Modal -->
	{#if showCreateModal}
		<div class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm animate-fade-in">
			<div class="bg-slate-900 border border-slate-700 rounded-2xl shadow-2xl p-6 w-full max-w-md mx-4">
				<h3 class="text-lg font-semibold text-white mb-4">Create New User</h3>
				<div class="space-y-4">
					<div>
						<label for="new-college-id" class="block text-xs font-medium text-slate-400 mb-1">College ID</label>
						<input id="new-college-id" type="text" bind:value={newUser.collegeId} placeholder="CS2024001" class="input" />
					</div>
					<div>
						<label for="new-name" class="block text-xs font-medium text-slate-400 mb-1">Full Name</label>
						<input id="new-name" type="text" bind:value={newUser.name} placeholder="Amit Joshi" class="input" />
					</div>
					<div>
						<label for="new-email" class="block text-xs font-medium text-slate-400 mb-1">Email</label>
						<input id="new-email" type="email" bind:value={newUser.email} placeholder="amit@student.edu" class="input" />
					</div>
					<div>
						<label for="new-role" class="block text-xs font-medium text-slate-400 mb-1">Role</label>
						<select id="new-role" bind:value={newUser.role} class="input">
							<option value="STUDENT">Student</option>
							<option value="PROFESSOR">Professor</option>
							<option value="ADMIN">Admin</option>
						</select>
					</div>
					<div>
						<label for="new-password" class="block text-xs font-medium text-slate-400 mb-1">Temporary Password</label>
						<input id="new-password" type="password" bind:value={newUser.password} placeholder="Min 8 characters" class="input" />
					</div>
					<div class="flex gap-3 pt-2">
						<button onclick={() => showCreateModal = false} class="btn-outline flex-1">Cancel</button>
						<button class="btn-primary flex-1">Create User</button>
					</div>
				</div>
			</div>
		</div>
	{/if}
</div>
