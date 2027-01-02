package myn

import "testing"

func TestRepeatLabel(t *testing.T) {
	tests := []struct {
		name string
		rule string
		want string
	}{
		{name: "empty", rule: "", want: "-"},
		{name: "daily", rule: "FREQ=DAILY", want: "daily"},
		{name: "weekly interval", rule: "FREQ=WEEKLY;INTERVAL=2", want: "every 2 weeks"},
		{name: "weekly days", rule: "FREQ=WEEKLY;BYDAY=MO,WE,FR", want: "weekly on Mon, Wed, Fri"},
		{name: "monthly day", rule: "FREQ=MONTHLY;BYMONTHDAY=15", want: "monthly on day 15"},
		{name: "last weekday of month", rule: "FREQ=MONTHLY;BYDAY=-1FR", want: "monthly on last Fri"},
		{name: "second to last weekday of month", rule: "FREQ=MONTHLY;BYDAY=-2FR", want: "monthly on 2nd to last Fri"},
		{name: "third to last weekday of month", rule: "FREQ=MONTHLY;BYDAY=-3MO", want: "monthly on 3rd to last Mon"},
		{name: "yearly month", rule: "FREQ=YEARLY;BYMONTH=5;BYMONTHDAY=10", want: "yearly on day 10 in May"},
		{name: "from completion", rule: "FREQ=DAILY;FROMCOMP", want: "daily from completion"},
		{name: "fast forward", rule: "FREQ=DAILY;FASTFORWARD", want: "daily fast-forward"},
		{name: "parent", rule: "PARENT", want: "with parent"},
		{name: "interval of one", rule: "FREQ=WEEKLY;INTERVAL=1", want: "weekly"},
		{name: "invalid interval", rule: "FREQ=WEEKLY;INTERVAL=x", want: "weekly"},
		{name: "first weekday", rule: "FREQ=MONTHLY;BYDAY=1MO", want: "monthly on 1st Mon"},
		{name: "several ordinals", rule: "FREQ=MONTHLY;BYDAY=2TU,3WE,4TH", want: "monthly on 2nd Tue, 3rd Wed, 4th Thu"},
		{name: "teen ordinals", rule: "FREQ=YEARLY;BYDAY=11MO,12MO,13MO,21MO", want: "yearly on 11th Mon, 12th Mon, 13th Mon, 21st Mon"},
		{name: "unknown day and month", rule: "FREQ=YEARLY;BYDAY=XX;BYMONTH=13", want: "yearly on XX in 13"},
		{name: "count", rule: "FREQ=DAILY;COUNT=3", want: "daily for 3 times"},
		{name: "until", rule: "FREQ=DAILY;UNTIL=20260630", want: "daily until 20260630"},
		{name: "lower case with spaces", rule: " freq = daily ; ; interval = 2 ", want: "every 2 days"},
		{name: "unknown frequency", rule: "FREQ=SECONDLY", want: "FREQ=SECONDLY"},
		{name: "unknown", rule: "SOMETHING", want: "SOMETHING"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := RepeatLabel(test.rule); got != test.want {
				t.Fatalf("RepeatLabel(%q) = %q, want %q", test.rule, got, test.want)
			}
		})
	}
}
