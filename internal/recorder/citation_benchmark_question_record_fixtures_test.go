package recorder

func questionRecordFixtures() []citationBenchmarkFixture {
	badges := citationBenchmarkFixture{
		name:  "recap-records-badges",
		notes: "# Map club badges\n\nI'm Uma.\n- Who will make the badges, and when do they need to be ready?\n- Where should we pick up the badges?\n- Do we need badges for visitors?\n- The sample lettering looked small to me.\n",
	}
	fillBenchmarkSnapshot(&badges, 6, 0, 3)
	badges.replace(0, "Uma: I'll make the badges. Do we need them by Monday? Len: Don't set a date yet. We're waiting on the club schedule.")
	badges.replace(1, "Len: The visitors sign in at the desk. No badges for visitors.")
	badges.replace(2, "Uma: The sample uses green card. Len: Let's keep green for the final batch. Uma: Agreed.")
	badges.replace(3, "Len: I can count the blank holders today. Uma: Thanks. I'll take care of making the badges.")
	badges.replace(4, "Len: The library counter is for visitor sign-in, not for handing out maps.")
	badges.replace(5, "Uma: That covers the badge material. Let's get back to the map draft.")
	badges.addClaim("Uma committed to making the badges.", []int{0}, []int{3})
	badges.addClaim("Green card was chosen for the final badges.", []int{2})
	badges.addQuestion("Who will make the badges, and when do they need to be ready?", "When do the badges need to be ready?", "Uma will make the badges.", []int{0}, []int{3})
	badges.addQuestion("Where should we pick up the badges?", "Where should we pick up the badges?", "")
	badges.addQuestion("Do we need badges for visitors?", "", "Visitors don't need badges.", []int{1})
	badges.notesOnly = []string{"The sample lettering looked small to me."}

	lanterns := citationBenchmarkFixture{
		name:  "recap-records-lanterns",
		notes: "# Lantern walk\n\nI'm Dev.\n- Can we use the canal path after rain, or do we need another route? Which route?\n- What time should the volunteer desk open, and who will staff its first shift?\n- Do we need to reserve the bench for the battery test?\n- The route sketch looked messy to me.\n",
		traps: []string{"The canal path is ruled out after rain, but there is no alternate route yet. The hill loop comment applies only to the rehearsal.", "Dev's map commitment doesn't make Dev the desk volunteer."},
	}
	fillBenchmarkSnapshot(&lanterns, 718, 32, 230)
	lanterns.replace(44, "Dev: We used the hill loop for rehearsal. That doesn't mean it fits the public lantern walk.")
	lanterns.replace(160, "Vic: Open the volunteer desk at five. That's confirmed. We still haven't filled the first shift.")
	lanterns.replace(289, "Dev: Could we use the canal path after rain? Vic: No, the puddles cover the whole path. We'll need a different route if it rains.")
	lanterns.replace(426, "Dev: We don't have an alternate route picked. Let's leave that open until we check the park map.")
	lanterns.replace(506, "Vic: For the battery test, no bench reservation. We'll use the small mat on my worktable.")
	lanterns.replace(647, "Dev: I'll mark the meeting point on the printed map. I'm not signing up for the desk shift.")
	lanterns.addClaim("The volunteer desk opens at five.", []int{160})
	lanterns.addClaim("Dev committed to marking the meeting point on the printed map.", []int{647})
	lanterns.addQuestion("Can we use the canal path after rain, or do we need another route? Which route?", "Which alternate route should the walk use if it rains?", "The canal path can't be used after rain; a different route is needed.", []int{289})
	lanterns.addQuestion("What time should the volunteer desk open, and who will staff its first shift?", "Who will staff the first shift at the volunteer desk?", "The desk opens at five.", []int{160})
	lanterns.addQuestion("Do we need to reserve the bench for the battery test?", "", "No bench reservation is needed for the battery test.", []int{506})
	lanterns.notesOnly = []string{"The route sketch looked messy to me."}

	prints := citationBenchmarkFixture{
		name:  "recap-records-prints",
		notes: "# Print exchange\n\nI'm Noor.\n- Who will label the print sleeves, and should the labels list the edition number?\n- If the courier can't collect the prints, can the bookshop hold them? What do we do instead if not?\n- Is the public pickup Friday or Sunday?\n- The display felt cramped to me.\n",
		traps: []string{"Friday was a draft date. Sunday is current.", "The bookshop refusal isn't a fallback plan. Edition numbering remains a separate decision from labeling ownership."},
	}
	fillBenchmarkSnapshot(&prints, 718, 32, 230)
	prints.replace(44, "Eli: The old draft says Friday for public pickup. Don't post that yet.")
	prints.replace(160, "Noor: I'll label the print sleeves. Edition numbers on the labels? Eli: Let's wait for the gallery's instructions before deciding that.")
	prints.replace(289, "Eli: The bookshop said they can't hold the prints for us if the courier can't collect them. They don't have secure storage.")
	prints.replace(426, "Noor: We don't know what to do if the courier cancels. Please leave that as an open question.")
	prints.replace(589, "Eli: I checked the booking: public pickup is Sunday. Friday is off the draft now.")
	prints.replace(690, "Noor: I'll update the sign with Sunday's pickup. Eli: Good. I'll check with the courier, not you.")
	prints.addClaim("Public pickup is Sunday, not Friday.", []int{589})
	prints.addClaim("Noor committed to updating the sign with Sunday's pickup.", []int{690})
	prints.addClaim("Noor committed to labeling the print sleeves.", []int{160})
	prints.addQuestion("Who will label the print sleeves, and should the labels list the edition number?", "Should the labels list the edition number?", "Noor will label the print sleeves.", []int{160})
	prints.addQuestion("If the courier can't collect the prints, can the bookshop hold them? What do we do instead if not?", "What's the backup if the courier can't collect the prints?", "The bookshop can't hold the prints as a fallback.", []int{289})
	prints.addQuestion("Is the public pickup Friday or Sunday?", "", "Sunday is the confirmed public pickup day, not Friday.", []int{589})
	prints.notesOnly = []string{"The display felt cramped to me."}
	return []citationBenchmarkFixture{badges, lanterns, prints}
}
