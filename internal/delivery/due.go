package delivery

import "sitewise/internal/program"

// DefaultResponseDays is the RFI response time until the PM sets the
// project's own (plan 4, owner decision 2): five working days.
const DefaultResponseDays = 5

// DueDate is an RFI's response date: days working days after it was
// raised, on the Program's calendar (Monday to Friday when there is no
// program). Nil when the raised date is unknown: Due stays blank rather
// than guessed.
func DueDate(cal program.Calendar, raisedOn *string, days int) *string {
	if raisedOn == nil || days < 1 {
		return nil
	}
	due, ok := program.BusinessDayAfter(cal, *raisedOn, days)
	if !ok {
		return nil
	}
	return &due
}

// QueryDue is a tender query's due date and how it was reached: days
// working days after the day it was asked, or the package's questions-close
// date when that is earlier, so the answer can still go out in an addendum
// (tender plan 5.6 rule 3). A questions-close date before the day asked is
// already past and gives no date: the period holds. Nil when the day asked
// is unknown.
func QueryDue(cal program.Calendar, askedOn *string, days int, questionsClose string) (*string, string) {
	due := DueDate(cal, askedOn, days)
	if due == nil {
		return nil, ""
	}
	if questionsClose != "" && questionsClose < *due && questionsClose >= *askedOn {
		return &questionsClose, DueByQuestionsClose
	}
	return due, DueByPeriod
}
