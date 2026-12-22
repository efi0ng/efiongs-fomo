// Package words decides every word and state the Services Monitor's header and Now tab show, from the readings of its sources
// (the Python monitor's decisions, alerts, readiness, merge_idle, busy_words and the Now parts of view). The page draws what comes
// out of here and decides nothing. A reading that could not be made says "can't tell", never a guess.
package words
